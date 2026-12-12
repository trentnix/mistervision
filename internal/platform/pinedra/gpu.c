//go:build linux && cgo

#include "gpu.h"

#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>

/* The few SDL2 entry points used here, declared locally so the build needs no
 * SDL headers. Values match SDL 2.30, which Pinedra's runtime ships. */
#define SDL_INIT_VIDEO 0x20u
#define SDL_INIT_JOYSTICK 0x200u
#define SDL_WINDOW_FULLSCREEN 0x1u
#define SDL_RENDERER_ACCELERATED 0x2u
#define SDL_RENDERER_PRESENTVSYNC 0x4u
#define SDL_PIXELFORMAT_ARGB8888 0x16362004u /* bytes B, G, R, X in memory: BGRX */
#define SDL_TEXTUREACCESS_STREAMING 1
#define SDL_BLENDMODE_NONE 0
#define SDL_BLENDFACTOR_ONE 2
#define SDL_BLENDOPERATION_ADD 1
#define SDL_ScaleModeLinear 1

struct mv_gpu {
    void *lib, *window, *renderer;
    void *texture[2]; /* [0] current, [1] previous */
    int size[2][2];
    int additive; /* custom blend mode: ONE, ONE */
    void *pad;    /* joystick 0, "MiSTer gamepad": the core passes MiSTer's first pad on */
    int (*Init)(uint32_t);
    const char *(*GetError)(void);
    void *(*CreateWindow)(const char *, int, int, int, int, uint32_t);
    void *(*CreateRenderer)(void *, int, uint32_t);
    void *(*CreateTexture)(void *, uint32_t, int, int, int);
    void (*DestroyTexture)(void *);
    int (*UpdateTexture)(void *, const void *, const void *, int);
    int (*SetTextureBlendMode)(void *, int);
    int (*SetTextureColorMod)(void *, uint8_t, uint8_t, uint8_t);
    int (*SetTextureScaleMode)(void *, int);
    int (*ComposeCustomBlendMode)(int, int, int, int, int, int);
    int (*SetRenderDrawColor)(void *, uint8_t, uint8_t, uint8_t, uint8_t);
    int (*RenderClear)(void *);
    int (*RenderCopy)(void *, void *, const void *, const void *);
    void (*RenderPresent)(void *);
    void (*Quit)(void);
    void *(*JoystickOpen)(int);
    void (*JoystickUpdate)(void);
    uint8_t (*JoystickGetButton)(void *, int);
    uint8_t (*JoystickGetHat)(void *, int);
};

#define LOAD(name) \
    if (!(*(void **)&g->name = dlsym(g->lib, "SDL_" #name))) { \
        snprintf(err, errlen, "libSDL2 has no SDL_" #name); \
        mv_close(g); \
        return -1; \
    }

int mv_open(mv_gpu **out, int width, int height, char *err, int errlen) {
    mv_gpu *g = calloc(1, sizeof *g);
    if (!g) {
        snprintf(err, errlen, "out of memory");
        return -1;
    }
    if (!(g->lib = dlopen("libSDL2-2.0.so.0", RTLD_NOW | RTLD_LOCAL))) {
        snprintf(err, errlen, "load Pinedra SDL2: %s", dlerror());
        free(g);
        return -1;
    }
    LOAD(Init) LOAD(GetError) LOAD(CreateWindow) LOAD(CreateRenderer) LOAD(CreateTexture)
    LOAD(DestroyTexture) LOAD(UpdateTexture) LOAD(SetTextureBlendMode) LOAD(SetTextureColorMod)
    LOAD(SetTextureScaleMode) LOAD(ComposeCustomBlendMode) LOAD(SetRenderDrawColor)
    LOAD(RenderClear) LOAD(RenderCopy) LOAD(RenderPresent) LOAD(Quit)
    LOAD(JoystickOpen) LOAD(JoystickUpdate) LOAD(JoystickGetButton) LOAD(JoystickGetHat)
    if (g->Init(SDL_INIT_VIDEO | SDL_INIT_JOYSTICK) != 0 ||
        !(g->window = g->CreateWindow("MiSTerVision", 0, 0, width, height, SDL_WINDOW_FULLSCREEN)) ||
        !(g->renderer = g->CreateRenderer(g->window, -1, SDL_RENDERER_ACCELERATED | SDL_RENDERER_PRESENTVSYNC))) {
        snprintf(err, errlen, "start Pinedra GPU: %s", g->GetError());
        mv_close(g);
        return -1;
    }
    /* out = previous * c + current: the X byte is not an alpha, so fade with
     * color modulation and add instead of alpha blending. */
    g->additive = g->ComposeCustomBlendMode(SDL_BLENDFACTOR_ONE, SDL_BLENDFACTOR_ONE, SDL_BLENDOPERATION_ADD,
                                            SDL_BLENDFACTOR_ONE, SDL_BLENDFACTOR_ONE, SDL_BLENDOPERATION_ADD);
    g->pad = g->JoystickOpen(0);
    *out = g;
    return 0;
}

static int ensure(mv_gpu *g, int slot, int width, int height) {
    if (g->texture[slot] && g->size[slot][0] == width && g->size[slot][1] == height)
        return 0;
    if (g->texture[slot])
        g->DestroyTexture(g->texture[slot]);
    g->texture[slot] = g->CreateTexture(g->renderer, SDL_PIXELFORMAT_ARGB8888, SDL_TEXTUREACCESS_STREAMING, width, height);
    if (!g->texture[slot])
        return -1;
    g->size[slot][0] = width;
    g->size[slot][1] = height;
    g->SetTextureScaleMode(g->texture[slot], SDL_ScaleModeLinear);
    return 0;
}

int mv_upload(mv_gpu *g, const uint8_t *pixels, int width, int height, int pitch, int keep) {
    if (keep) { /* the current picture becomes the fade's source; no copy */
        void *t = g->texture[0];
        int w = g->size[0][0], h = g->size[0][1];
        g->texture[0] = g->texture[1];
        g->size[0][0] = g->size[1][0];
        g->size[0][1] = g->size[1][1];
        g->texture[1] = t;
        g->size[1][0] = w;
        g->size[1][1] = h;
    }
    if (ensure(g, 0, width, height) != 0)
        return -1;
    return g->UpdateTexture(g->texture[0], NULL, pixels, pitch);
}

int mv_draw(mv_gpu *g, int fade) {
    g->SetRenderDrawColor(g->renderer, 0, 0, 0, 255);
    g->RenderClear(g->renderer);
    if (g->texture[0]) {
        uint8_t c = fade > 0 && g->texture[1] ? (uint8_t)(255 - fade) : 255;
        g->SetTextureBlendMode(g->texture[0], SDL_BLENDMODE_NONE);
        g->SetTextureColorMod(g->texture[0], c, c, c);
        g->RenderCopy(g->renderer, g->texture[0], NULL, NULL);
    }
    if (fade > 0 && g->texture[1]) {
        g->SetTextureBlendMode(g->texture[1], g->additive);
        g->SetTextureColorMod(g->texture[1], (uint8_t)fade, (uint8_t)fade, (uint8_t)fade);
        g->RenderCopy(g->renderer, g->texture[1], NULL, NULL);
    }
    g->RenderPresent(g->renderer);
    return 0;
}

void mv_close(mv_gpu *g) {
    if (!g)
        return;
    if (g->Quit)
        g->Quit(); /* destroys the window, renderer and textures */
    if (g->lib)
        dlclose(g->lib);
    free(g);
}

int mv_pad(mv_gpu *g, uint32_t *buttons, int *hat) {
    if (!g->pad)
        return -1;
    g->JoystickUpdate();
    *buttons = 0;
    for (int i = 0; i < 12; i++)
        *buttons |= (uint32_t)(g->JoystickGetButton(g->pad, i) != 0) << i;
    *hat = g->JoystickGetHat(g->pad, 0);
    return 0;
}
