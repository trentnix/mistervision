#ifndef MISTERVISION_PINEDRA_H
#define MISTERVISION_PINEDRA_H
#include <stdint.h>
typedef struct mv_gpu mv_gpu;
/* SDL2 is loaded at run time from LD_LIBRARY_PATH, so builds need no SDK.
 * Every call must come from the thread that called mv_open. */
int mv_open(mv_gpu **out, int width, int height, char *err, int errlen);
/* Uploads BGRX rows. keep retains the previous picture for a crossfade. */
int mv_upload(mv_gpu *g, const uint8_t *pixels, int width, int height, int pitch, int keep);
/* Draws the current picture, the previous one weighted by fade (0-255) on top. */
int mv_draw(mv_gpu *g, int fade);
/* The pad's twelve buttons (A B X Y L R Select Start L2 R2 L3 R3) as bits, and
 * its hat (SDL_HAT_UP 1, RIGHT 2, DOWN 4, LEFT 8). Nonzero: no pad. */
int mv_pad(mv_gpu *g, uint32_t *buttons, int *hat);
void mv_close(mv_gpu *g);
#endif
