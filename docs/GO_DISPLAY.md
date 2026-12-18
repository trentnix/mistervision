# Display setup

The default keeps MiSTer's current display, normally 240p for NTSC or 288p for PAL. Optional interlaced output uses a standalone Menu core at 480i or 576i. Synchronization is automatic. Exit the application before changing settings.

## Choose an output

Install the application package and set `display.interlaced` to `false`. This keeps the current MiSTer display mode. The package includes everything needed to enable interlacing later. Its name does not force 240p or select a connector.

| Connection | Start here |
| --- | --- |
| Analog CRT | Keep working CRT timing. Use the tested scaler framebuffer path described below. Use settings for your adapter. |
| Composite output | See the NTSC 240p example below, tested with Super Video Custard. Settings depend on your adapter. |
| HDMI monitor | Keep interlacing off and use a supported HDMI timing. Keep the default framebuffer limits. |
| Optional 480i CRT output | Establish working output first, then follow [interlaced setup](#enable-or-disable-interlaced-output). |

HDMI scaling and automatic aspect handling are available starting with v1.5.0.

## INI profiles

Select the profile in MiSTer's **Config** menu before launching MiSTerVision. Main and the three root alternate slots work as before. With a Main_MiSTer build that supports [the INI folder](https://github.com/MiSTer-devel/Main_MiSTer/pull/1426), MiSTerVision can also use profiles in `/media/fat/INI/` from the standard MiSTer menu when MiSTer uses the SD card as its root storage. Reload Menu after adding, moving, or renaming profiles so MiSTer refreshes its cached file list.

If you launch from a replacement MiSTer host, select Main or a root alternate profile. A replacement host can interpret the shared profile number differently.

## ConsoleMode

When ConsoleMode is running, MiSTerVision temporarily uses the original MiSTer host and a standard framebuffer core. Exit returns to ConsoleMode. The Scripts launcher uses a separate process session so closing ConsoleMode’s terminal does not terminate the application. Launcher errors are recorded in `/tmp/mistervision-consolemode.log`. The handoff releases the terminal-switch lock left by ConsoleMode and waits for framebuffer activation before starting the application. HDMI uses the same framebuffer limits as a normal launch. Interlaced output uses the bundled core.

Choose Main or a root alternate profile before launching from ConsoleMode. The handoff switches between two MiSTer executables, which can support different INI layouts. If the selection cannot be resolved safely, startup stops before changing the display.

The active profile’s standard `[Menu]` settings must already support the intended output. A working native ConsoleMode CRT picture does not establish that the Linux framebuffer can reach the CRT. For progressive analog output, use the scaler with CRT-compatible timing or the native framebuffer route (`fb_terminal=2`, `vga_scaler=0`, `direct_video=0`, and `forced_scandoubler=0`) on a compatible Main and Menu core. MiSTerVision does not infer safe analog timing from an HDMI resolution or replace the user's connector settings.

The application adds an isolated `[MiSTerVisionFramebuffer]` section for host selection and console activation. The handoff preserves a valid native `fb_terminal=2` route and replaces older managed overrides that forced it to `1`. Native playback synchronization still requires an actual 640×240 or 640×288 framebuffer. Ambiguous timing-specific route overrides are not accepted as evidence of a valid native CRT configuration.

Existing display settings remain unchanged. Before the first change, it saves `<profile filename>.before-consolemode` beside the application settings. The interlaced section also selects the original host. These sections apply only to the application's named core configurations.

With [diagnostics enabled](GO_DIAGNOSTICS.md), startup records the saved ConsoleMode display selections and follows host, core, terminal, and framebuffer state through the handoff. It records only known settings and bounded numeric values.

The handoff was developed against ConsoleMode 1.1.4.2 on the maintainer's MiSTer. Keep the original `/media/fat/MiSTer` executable and `menu.rbf` installed. A ConsoleMode installation on disk does not activate this path unless its host is running.

## Composite and S-Video output

MiSTerVision draws through the Linux framebuffer. The scaler route below is tested with Super Video Custard. Recent Main and Menu cores also support a [native analog framebuffer route](#native-analog-framebuffer-fb_terminal2), which the SS1 composite contributor validated. Select the route appropriate for your hardware. Disabling `fb_terminal` does not solve the application’s display requirement.

The following **NTSC 240p** settings worked over composite through a Super Video Custard on a MiSTer Multisystem 2. Back up `/media/fat/MiSTer.ini`, then merge these keys into its existing `[Menu]` section. Preserve other sections. Exit MiSTerVision before editing and reload the Menu core afterward.

```ini
[Menu]
vga_mode=rgb
vga_scaler=1
vga_sog=0
composite_sync=0
forced_scandoubler=0
direct_video=0
fb_terminal=1
menu_pal=0
video_mode=640,30,60,70,240,4,4,14,12587
vscale_mode=0
vscale_border=8
```

Set `display.interlaced` to `false` in `settings.json` for this configuration. The border value suits my CRT’s overscan and can be adjusted. These are adapter-specific settings, not a preset for every composite or S-Video connection. The Custard converts RGB to composite/S-Video, so it uses `vga_mode=rgb`. Other adapters may require different settings.

Follow the [Custard manual](https://multisystem.uk/media/2025/04/Super_Video_Custard_Manual.pdf) for its NTSC/PAL, termination, and sync-on-green switches. Its normal game-core instructions use `vga_scaler=0`. The tested Custard framebuffer configuration above uses the scaler instead. Composite browsing and playback have been tested at 240p and 480i.

### Stationary dots on saturated composite colors

Nick Clyde reported a fine, stationary dot grid on blue skies, water, and menu backgrounds on one NTSC consumer CRT. His SuperStation One used progressive native output with `fb_terminal=2`, `vga_mode=subcarrier`, and a Menu refresh rate of 60.09 Hz. Color was stable. The default phase increment of 157430986910 locks the subcarrier to a whole number of cycles per frame, so the dots stay in the same place.

On that setup, adding the following line to `/media/fat/yc.txt` for the matching `MENU_60.1` timing shifted the pattern by half a cycle on alternating frames. Nick saw a fainter grid and the TV kept its color lock. Some dots remained.

```text
MENU_60.1=157429665560
```

If you try this adjustment, save the original entry first. Relaunch and check for `override:true` on the `mister.yc` diagnostic event. Restore the original entry (or remove the added line) to return to the default. The observation applies to this timing and composite CRT. Other timings and displays can behave differently.

## HDMI output

For a conventional HDMI monitor, use a timing supported by the monitor. For example, merge these keys into the existing `[Menu]` section of `/media/fat/MiSTer.ini` and set `display.interlaced` to `false` in `settings.json`:

```ini
[Menu]
direct_video=0
vga_scaler=0
fb_terminal=1
video_mode=0
vscale_mode=0
vscale_border=0
```

`video_mode=0` selects 720p60. Use `video_mode=8` for 1080p60. Replace any existing custom `[Menu]` timing when switching. This example leaves analog output on the core’s native path, which does not display MiSTerVision’s framebuffer. Do not enable the analog scaler with these HD timings on a standard-definition CRT or the Custard.

## Simultaneous analog and HDMI output

Many game cores send their native picture to analog while the scaler produces a separate HD picture for HDMI. MiSTerVision’s tested analog framebuffer path uses the scaler too. With `vga_scaler=1`, analog uses the timing selected by `video_mode`, as HDMI does. A 240p timing can work on the CRT while leaving an HDMI monitor blank because that monitor does not accept the timing. See [MiSTer’s video settings](https://mister-devel.github.io/MkDocs_MiSTer/advanced/ini/).

With this scaler path, simultaneous display requires both displays to accept the output timing, or an external scaler to convert the CRT-compatible signal for the modern display. Independent HD and CRT framebuffer playback is not a validated MiSTerVision configuration. The interlaced RGB path also enables `direct_video`, which MiSTer documents as incompatible with ordinary HDMI monitors. See [Direct Video](https://mister-devel.github.io/MkDocs_MiSTer/advanced/directvideo/).

### CRT overscan

If the CRT clips titles or controls, add `safe_margin` to the existing `display` section in `settings.json` and restart MiSTerVision. Each value adds to the normal UI padding in logical pixels. On a 640×240 framebuffer, a left margin of 24 moves a list title from approximately x=24 to x=48. Start with the clipped edge and leave the others at zero.

```json
{
  "display": {
    "safe_margin": {
      "left": 24,
      "right": 0,
      "top": 0,
      "bottom": 0
    }
  }
}
```

Omitted edges default to zero. Each horizontal edge accepts 0–64 and each vertical edge accepts 0–16. The margins apply to menus, captions drawn by MiSTerVision, and playback controls. Video, photos, and backgrounds keep their full frame. This works with the native analog framebuffer (`fb_terminal=2`) and the scaler. Only the scaler uses `vscale_border`.

### Subtitle placement

Set `subtitle_vertical_offset` in the `display` section of `settings.json` and restart MiSTerVision. A positive integer moves client-drawn subtitles and Live TV captions down in logical pixels. A negative integer moves them up. The default is `0`. MiSTerVision limits movement to the safe area and keeps captions above open playback controls. Server-burned subtitles follow the placement in the video frame.

```json
{
  "display": {
    "subtitle_vertical_offset": -8
  }
}
```

### Native analog framebuffer (`fb_terminal=2`)

Recent Main and Menu cores can display a CRT-sized Linux framebuffer through the native analog path with `fb_terminal=2`, `vga_scaler=0`, `direct_video=0`, and `forced_scandoubler=0`. This path differs from the scaler configuration above. MiSTerVision automatically enables native analog synchronization when those settings resolve in the active INI profile and the framebuffer is 640×240 or 640×288. HDMI, scaler output, and interlaced output retain their existing synchronization paths. No replacement Menu core or additional application setting is required.

The native reader can change framebuffer addresses between scanlines. The player waits for a fresh analog VSync counter transition before changing pages. Both pages keep one black pixel row at the top and bottom because the core prefetches its first row before VSync. The player rejects transitions observed across scheduling delays and stops with a diagnostic error if the counter is unavailable or stops advancing. The framebuffer dimensions and signal timing stay unchanged.

Startup diagnostics record `native_analog_sync`. Player logs report flip counts, scheduling retries, late submissions, and maximum submission time. If a `[video=...]` section overrides the framebuffer route, automatic selection stays disabled because the client cannot establish Main's exact refresh-rate match from the INI alone.

Local regression checks cover route selection, 240-line and 288-line buffers, counter wraparound, scheduling delays, missing counters, and the existing scaler protocol. The [SS1 composite reporter confirmed smooth, tear-free SD and HD-source playback with the test build](https://github.com/trentnix/mistervision/issues/48#issuecomment-6292276662). HD sources are transcoded to the playback framebuffer size. This report does not establish native HD decoding performance or PAL composite color compatibility.

## HDMI framebuffer scaling

On non-CRT framebuffers, the client asks Main to reduce the framebuffer while the FPGA scaler enlarges it across the existing output. HDMI timing stays unchanged. The default ceiling is 640×480. Both 1280×720 and 1920×1080 signals use a 640×360 framebuffer, with a centered 4:3 browsing viewport. Video fills the screen according to `display.aspect_ratio`. Overlays retain their proportions within a centered 4:3 area. Native 640×240, 640×288, 640×480, and 640×576 CRT rasters keep their dimensions, including full-height interlaced playback.

Keep the default limits for initial use. On the maintainer’s 1080p HDMI setup, Live TV dropped frames with a 960×540 framebuffer and became much smoother after returning to 640×360. The smaller framebuffer also produced satisfactory browsing and overlay quality. One framebuffer size applies to the entire application, including browsing and all video playback.

Browsing text and artwork render at the pixels available in the centered 4:3 viewport. The logical layout stays 640×288, so raster resolution does not change visible rows or menu proportions. Navigation hints and the clock retain their bitmap font. Native CRT rendering and video overlay resolution keep their existing paths.

### Optional framebuffer limits

`display.framebuffer_max_width` and `display.framebuffer_max_height` default to 640 and 480. Omitted or zero values use those defaults. Valid nonzero limits are 320–1920 pixels wide and 240–1080 pixels high. Invalid values stop startup.

Main supports divisors of one through four. The client selects the smallest divisor whose even-sized framebuffer fits both limits. If no divisor fits, startup stops and restores Menu. These are framebuffer ceilings, not HDMI signal settings.

Higher limits are experimental. They increase work for both browsing and playback, even when the server sends smaller video. A 960×540 framebuffer provides a 720×540 browsing raster. A 1280×720 framebuffer provides 960×720. An isolated MiSTer benchmark measured approximately 12 ms and 23 ms per cached carousel frame at those browsing sizes, before display presentation. The 720-line raster alone exceeds a 60 Hz frame budget.

The application does not yet switch to a smaller framebuffer when video starts. Keep the defaults unless you have checked Live TV, movies, overlays, and audio sync at the larger size.

The session first probes at one-quarter signal dimensions to avoid allocating a full HD or larger framebuffer. It uses Main's [`fb_cmd0` command](https://github.com/MiSTer-devel/Main_MiSTer/blob/master/video.cpp), waits for the kernel to acknowledge the dimensions, and starts the client only afterward. It writes no persistent display configuration. After configuration, the supervisor pauses Main so the client and player have exclusive access to the FPGA scanout controls. Progressive CRT output uses the same supervisor without changing framebuffer dimensions. Exit resumes Main and restores Menu. A supervisor stops orphaned decoders before restoring hardware after a failure. Use the matching updated application and MPlayer together.

Local tests cover negotiation, rejected settings, native picture geometry, real desktop decoding, and overlay composition. On a MiSTer connected through an HDMI connection to a monitor, 720p and 1080p tests both negotiated a 640×360 framebuffer and played video successfully. The 1080p test also had responsive menus. Playback diagnostics showed steady position advancement, which does not measure visible frame drops. Returning from the 720p application restored the 1280×720 menu framebuffer. The higher 960×540 limit was tested and reduced Live TV smoothness. The scaler does not fix an analog route that cannot display the Linux framebuffer. Do not infer connector type or CRT capability from framebuffer dimensions alone.

Diagnostics also report `browsing_width` and `browsing_height`, independently of the logical `ui_width` and `ui_height`. Diagnostics report the render framebuffer as `output_width` and `output_height` in `application.display`. Those dimensions are not the HDMI signal resolution. Unsafe native dimensions produce an “Unsupported display mode” message before opening a stream. Audio-only playback does not require video dimensions.

## Display aspect

`display.aspect_ratio` accepts `"auto"` (the default), `"4:3"`, or `"16:9"`. Invalid values stop startup. Auto preserves the four native CRT rasters as 4:3 and infers other outputs from framebuffer proportions. Explicit values describe the screen even when its pixels are not square. They do not change signal timing. Restart after changing the setting.

The output layer and decoder receive the same resolved aspect. Native MPlayer and the desktop libmpv helper fit Original to the full video canvas and crop Zoom to the screen aspect. On widescreen displays, all UI backgrounds fill the display, including About, connections, sign-in, updates, browsing, and music playback. Mosaics, custom backgrounds, and movie, show, season, and music artwork preserve their proportions and crop to fill. Titles, posters, metadata, and controls stay in the centered 4:3 viewport. The presenter keeps those layouts at 4:3, and the output backend centers overlays without stretching their text. A separate full-output presentation method lets video fill the framebuffer without changing browsing geometry. The native filter keeps its four-argument legacy fit for older invocations. Updated clients pass a fifth display-aspect argument and require the matching player.

Widescreen fitting has local native-filter and real desktop-decoder coverage. Auto aspect has also been visually checked on the maintainer’s CRT and HDMI display.

## Enable or disable interlaced output

The single [application package](GO_BUILD.md#release-bundles) includes the matching client, player, and [interlaced core with the Y/C extension](../fpga/interlaced/README.md). Enable interlacing through `settings.json`, not a different download. Existing installations retain their configuration. Source builds must still place the pinned core beside `settings.json`, normally in `/media/fat/mistervision`. The supported core has this SHA-256:

```text
24baa391734c04d66c937fb7abfa6b4b9f6548b49b21d66abbb6726d027a7fa8
```

To change an existing installation, set the `display` section in `settings.json`:

```json
{
  "display": {
    "interlaced": true
  }
}
```

Use this mode only with a compatible CRT route. Ordinary HDMI monitors must keep interlacing disabled.

Launch **MiSTerVision** from the normal Scripts menu using the intended MiSTer INI profile. The client verifies and loads the core, then restores the normal menu on exit. No replacement of `MiSTer`, `menu.rbf`, or the kernel is part of this setup. Zaparoo is not required.

To return to progressive output, set `interlaced` to `false` or omit the section. Preserve other settings when editing. The same launcher supports both modes.

### Experimental interlaced S-Video and composite

Starting with v1.7.3, the bundled core includes experimental Y/C encoding for interlaced framebuffer output, with corrected PAL color calculations and aligned picture-edge timing. If your native analog adapter requires `vga_mode=svideo` or `vga_mode=cvbs`, keep that setting in the active INI profile and enable `display.interlaced`. The launcher inherits your color standard and sync settings. Install the matching client and core together. An older interlaced core cannot encode this framebuffer path.

This path still needs direct S-Video/composite hardware validation. Test from a working progressive configuration and check color, stable field sync, and playback before relying on it. Super Video Custard converts RGB externally and must retain `vga_mode=rgb`. The new route does not add Y/C encoding to HDMI DAC adapters.

## Configuration changes and recovery

The application writes `Interlaced.mgl` beside `settings.json` and a marked `[MiSTerVisionInterlaced]` section in the active MiSTer INI profile. Before its first change, it saves `<profile filename>.before-interlaced` beside `settings.json`. Backups for folder profiles use the prefix `INI-`, for example `INI-CRT.ini.before-interlaced`. Backups are fully written and synced before their final names are published. Existing backups are preserved.

Existing sections remain intact. An unmarked section with the same name causes an error instead of being overwritten. Disabling interlacing leaves the isolated section available for later use.

The scoped section inherits color encoding, sync, and PAL/NTSC settings. All supported encodings enable `direct_video` and `forced_scandoubler` in this section. The bundled core requires the double-height framebuffer selected by `forced_scandoubler` and converts that timing to 15 kHz interlaced output. These rules do not establish compatibility with every cable or DAC.

The supervisor waits for the expected framebuffer, manages console modes, and pauses Main while the child owns hardware. While the client runs, keyboard input to the login prompt on tty1 is off, so remote and keyboard presses do not reach it. The client reads input devices directly and is unaffected. The supervisor stops orphaned decoders, restores consoles and their keyboard mode, and resumes Main. The Scripts launcher reloads the menu after successful exit in either mode. The supervisor reloads the menu after a failure, before an update restart, or when run without the launcher.

Zaparoo Frontend uses `/media/fat/zaparoo/MiSTer_Zaparoo` as its MiSTer host. Progressive output pauses that host for display ownership and resumes it before reloading the menu. Interlaced output selects standard `MiSTer` through its scoped INI section. Startup diagnostics include `zaparoo_host` and the known `main=zaparoo/MiSTer_Zaparoo` INI value. Automated checks cover host recognition and ambiguous ownership. Startup and return to the Zaparoo frontend still need hardware validation.

A display lock prevents two supervisors. SIGKILL of the supervisor bypasses cleanup and can require restarting MiSTer. [Supervisor logs](GO_DIAGNOSTICS.md) help diagnose failed handoffs.

Native output requires a kernel with working framebuffer mapping and VSync support. Early MiSTer Linux 6.18 builds omitted framebuffer callbacks and failed with `mmap framebuffer: No such device`. That failure requires the [kernel callback fix](https://github.com/MiSTer-devel/Linux-Kernel_MiSTer/commit/ea2212221ad137cf26bf5caa7ad3dab7216435a6), not an application setting.

## Picture and timing

The UI layout remains 640×240 or 640×288. Interlaced video uses all 640×480 or 640×576 pixels. Letterboxing and shared overlays are centered in that full framebuffer. Original/Zoom, subtitles, captions, pause, and seeking retain their normal controls.

MPlayer draws each video frame on a back page while the scaler displays the front page. At the presentation deadline, MPlayer sends the back page’s address in two 16-bit writes. The scaler can sample the address at vertical sync between those writes. The two page addresses differ by a single bit in the high word, so the scaler always sees a complete page address.

A field counter prevents MPlayer from reusing the previous page too early. Paused redraws follow the same rules. The loading indicator clears when MPlayer presents the first frame.

For 480i Live TV, Jellyfin and Plex conversion is capped at 30000/1001 fps. Progressive NTSC uses 30 fps and PAL uses 25 fps. Slower sources are not forced to those rates. The player retains audio-clock correction and does not force playback speed. Interlaced output does not recover source fields lost during conversion or add 50/60 fps transcoding. Film-rate material can retain normal 3:2 cadence, and thin detail can show interline flicker.

## How I test display changes

I test on a MiSTer Multisystem 2 with a consumer 4:3 CRT and an HDMI monitor. CRT checks include 240p and 480i, using RGB through a 9-pin Retrovision cable, direct YPbPr through a VGA-to-component cable, and composite through a Super Video Custard. HDMI checks use 720p and 1080p output with automatic aspect handling and the default framebuffer limits. Composite checks included 480i video playback. Component checks included progressive and interlaced startup, playback, and return to Menu.

I check carousel and list navigation, preview text, playback, seeking, controls shown and dismissed, picture changes, and return to the MiSTer menu. I compare Live TV motion and audio synchronization while choosing framebuffer defaults. A 640×360 framebuffer kept Live TV smoother than 960×540 on the tested HDMI setup. Jellyfin and Plex are both used for testing, including Jellyfin 12.

Automated tests exercise display negotiation, aspect ratios, framebuffer presentation, overlay composition, progressive and interlaced page ownership, startup recovery, and decoder timing. Headless tests run locally and in CI. Release checks verify the packaged binaries, checksums, and updater recovery. An isolated MiSTer smoke check runs the packaged client and player without changing the installed application or display settings.

A contributor has validated 288p and 576i RGB output as documented below and reported working progressive and interlaced component output. PAL composite/S-Video encoding and other output paths still need validation. ConsoleMode was tested on the maintainer’s MiSTer Multisystem 2. On an NTSC SuperStation One, a contributor confirmed composite color during progressive and interlaced playback after the supervisor programmed the Y/C encoder. The same tester confirmed that exiting from either mode returned to a controller-responsive ConsoleMode menu in about 12 seconds. [SS1 color test](https://github.com/trentnix/mistervision/issues/60#issuecomment-7266315115) · [ConsoleMode return test](https://github.com/trentnix/mistervision/issues/62#issuecomment-7297905749). See [open hardware work](GAP_ANALYSIS.md#open-compatibility-work).

The composite 240p setup uses `vga_scaler=1` and `composite_sync=0` in `[Menu]`, with a 15 kHz timing. Interlaced output uses the bundled core and its scoped settings. Hardware, adapters, and televisions vary, so reports should include the connection and relevant `MiSTer.ini` settings.

## Reported PAL RGB and component configurations

Redphosphors reported stable progressive and interlaced output with MiSTerVision v1.7 and an Analog IO Board v6.1 on two setups:

| Connection | Display | Validation |
| --- | --- | --- |
| RGBS | Sony PVM-14N6U | [Reported working 288p and 576i](https://github.com/trentnix/mistervision/issues/28#issuecomment-6258728639), with framebuffer sizes and interlaced mode confirmed by logs. |
| YPbPr component | NTSC Samsung TV, model unspecified, reported to accept PAL resolution and frequency | [Reported working progressive and interlaced output](https://github.com/trentnix/mistervision/issues/28#issuecomment-6258778429), without a separate diagnostic capture. |

Both reports describe readable UI scaling, working music and video playback, correct overlays, and audio/video that appeared to remain synchronized. Both progressive configurations use the same 640×288, 50 Hz timing through the scaler. The RGB settings are below. The component report changes only `vga_mode=rgb` to `vga_mode=ypbpr` in this block.

```ini
[Menu]
vga_mode=rgb
vga_scaler=1
vga_sog=0
composite_sync=0
forced_scandoubler=0
direct_video=0
fb_terminal=1
menu_pal=1
video_mode=640,24,64,72,288,5,5,14,12480
vscale_mode=0
vscale_border=8
```

These settings describe the contributor's working setup, not a universal PAL preset. Back up the active INI profile before changing settings. Preserve unrelated settings and use timings supported by the connected display.

The [diagnostic capture](https://github.com/trentnix/mistervision/issues/28#issuecomment-6258872304) shows a 640×288 Menu framebuffer followed by a 640×576 framebuffer with `MiSTerVisionInterlaced` active and interlacing enabled. The contributor [confirmed the capture used RGBS to the Sony PVM](https://github.com/trentnix/mistervision/issues/28#issuecomment-6259011961). Together with the visual report, these logs validate the 576i mode on that setup. The logs end during playback startup, so sustained playback and audio/video synchronization are supported by the contributor's observations, not a full playback trace.

The capture includes a leftover global `vga_mode=ypbpr` alongside `[Menu] vga_mode=rgb`. The contributor identified that the global setting needed correction for the Sony setup. Do not copy the leftover global value as part of the RGB configuration.

RGB and component output do not validate PAL composite or S-Video color encoding. These scaler configurations also do not validate the native analog path in [issue #48](https://github.com/trentnix/mistervision/issues/48).

## VGA PC monitors and startup validation

A VGA PC monitor needs its own supported scan timing. Do not use a television's 240p or 480i timing merely because both displays are CRTs. Start with `display.interlaced: false`, `fb_terminal=1`, and `vga_scaler=1` for analog framebuffer output. Apply the timing in the active INI profile's `[Menu]` section. Keep other cores' settings unchanged.

The client checks the active Menu configuration before opening the normal framebuffer. If `fb_terminal=0`, startup stops with the INI filename and instructions to enable the framebuffer. The check uses the existing profile and section parser, including alternate INI profiles and Menu overrides. ConsoleMode and interlaced supervisors prepare their own settings. `vga_scaler=0` is not rejected because HDMI can use that setting. The client cannot infer a connected monitor's supported timings from its framebuffer dimensions.

With default framebuffer limits, a 720×480 signal produces a 360×240 playback framebuffer, while 1280×480 produces 640×240. The latter uses the established 4:3 non-square-pixel raster. The signal dimensions alone do not describe the physical screen's aspect ratio. Set `display.aspect_ratio` explicitly if automatic selection does not match the screen. These timings are examples for diagnosis, not universal VGA monitor presets.
