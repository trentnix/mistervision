# Media playback

MiSTer uses the patched MPlayer. Local development uses Python/libmpv inside Ghostty. FFplay is an alternate test player with a separate video window. All paths share browsing and playback state. Server adapters own reporting.

Jellyfin and [Plex](GO_PLEX.md) share playback controls and output paths. Each adapter handles stream preparation, progress reporting, and tuner ownership for its server.

If the player reports no playback position within 30 seconds, playback stops and a wrapped “Playback didn't start” message offers retry guidance for eight seconds. Starting playback clears the message. Diagnostics retain the `playback.startup-timeout` event. The timeout does not identify the cause of a slow start. Other failures distinguish a stream that could not start from interrupted playback. A routine progress-reporting failure shows a warning without stopping album or playlist advancement. The warning stays visible across track changes until its eight-second deadline. Subtitle and track-navigation failures offer retry guidance without exposing provider errors.

The browser’s `playbackQueue` owns local and remote queue entries and decoder handoff. Remote command handling and queue publication remain in `remote_commands.go` and `remote_source.go`. Paged playlists retain their separate navigation state.

## Players and local use

| Player | Current use | Limits |
| --- | --- | --- |
| MPlayer | Everyday MiSTer playback with shared CRT and HDMI overlays. | Requires the matching patched ARM build. |
| Python/libmpv | Inline Ghostty video and controllable desktop music. | Requires Python 3 and libmpv. Terminal uploads can limit smoothness. |
| FFplay | Alternate desktop video and automated decoding tests. | No shared overlay in its video window, no live picture changes, no audio seeking or audio-level feedback. |

For video inside Ghostty:

```sh
python3 tools/ghostty/video_player.py --check
python3 tools/ghostty/ghostty_harness.py --browse --ntsc --inline-video --settings settings.json
```

Without `--inline-video`, the harness uses FFplay for video. Keep keyboard focus in Ghostty for client controls. The harness uses the Python/libmpv helper for music in either video mode. Direct headless runs without an audio helper use FFplay for music too. MiSTer needs neither Python nor libmpv. See the [harness guide](../tools/ghostty/README.md) and [MPlayer build](GO_BUILD.md#mplayer).

MiSTer's MPlayer retains an 8 MiB read-ahead cache. Recorded video prefills 20% before decoding. Live TV begins demuxing without a cache prefill because a low-bitrate broadcast may not supply 1.6 MiB before the 30-second startup deadline. The frame timer starts when the first decoded image is ready, so opening and buffering do not cause a catch-up burst after loading or seeking.

## Playback controls

| Action | Xbox controller | Keyboard |
| --- | --- | --- |
| Show/hide controls | D-pad or left-stick Up/Down | Up / Down |
| Seek backward/forward | D-pad or left-stick Left/Right | Left / Right or J / L |
| Previous/next music track or queued video | LB / RB | [ / ] or Page Up / Page Down |
| Pause/resume | B | Enter or B |
| Stop and return | A | Escape or A |
| Video options / music repeat and shuffle | Select | Tab |
| Music background / indicated video segment skip | X | O |
| Open Chapters from a video preview or the playback controls | Y | C |
| Show/hide music track info | Y | I |

[Input profiles](GO_INPUT.md) control hardware bindings and badge labels. Music and video controls stay visible for five seconds. Pausing or resuming hides the controls and shows the matching icon in the upper right for 1.5 seconds. The icon fades over the final 100 milliseconds. Menu toggles and track changes act once per press.

Changing items with Next or Previous starts playback even if the previous item was paused. An explicit Pause after requesting the change is retained while the next item loads.

Held directional and explicit seek bindings repeat at a steady rate, capped at one step every 250 ms. Video steps are 30 seconds and music steps are 10 seconds. Live TV does not seek. Previous/next video requires a playlist or playback queue. Triggers are unassigned by default and can be configured through an input profile.

On an unwatched resumable video's details screen, Open resumes and SELECT/Tab restarts from zero. Restart is a selection-screen action, not an in-playback control. [Photos](GO_BROWSING.md#photos) retain Left/Right navigation and Up for controls. See [music](GO_MUSIC.md) for album queues and shuffle.

## Chapters

On the video preview, press Y on the default controller or C on the keyboard when **Chapters** appears. Select a chapter with B or Enter to start playback there using the audio and subtitles you chose on the preview. A or Esc returns to the preview.

Press Up or Down during a recorded video to show the playback controls. If **Chapters** appears, press Y on the default controller or C on the keyboard to open the thumbnail strip. Left/Right previews nearby chapters without seeking. **Current** marks the chapter playing now. Press B or Enter to select the highlighted chapter, or A or Esc to close the strip. Playback moves to the start of the selected chapter and preserves pause state.

The shortcut requires chapter metadata and at least one available chapter image. If you expect chapters but the shortcut is missing, check [Jellyfin chapter image extraction](https://jellyfin.org/docs/general/server/metadata/chapter-images/) or [Plex's Generate chapter thumbnails setting](https://support.plex.tv/articles/200289526-library/).

## Segment skipping

When the server supplies a supported segment, a small prompt appears in the upper-right corner for up to eight seconds when you enter that segment. Press X on the default controller mapping or O on the keyboard to skip. The prompt uses the configured `options` binding and stays clear of subtitles and the playback controls. Skipping is manual. Ignore the prompt to keep watching. Up/Down brings the prompt back with the playback controls if the current position is still inside a skippable segment. Once manually opened, the prompt follows the controls and disappears when they close or the segment ends.

Plex supplies analyzed intro, credits, and commercial markers when available for the item and account. Jellyfin 10.10 and later supplies Intro, Outro, Recap, Preview, and Commercial segments through its media-segment API. Jellyfin needs a segment-provider plugin and a completed media-segment scan. See [Jellyfin media segments](https://jellyfin.org/docs/general/server/metadata/media-segments/) and [Plex content skipping](https://support.plex.tv/articles/skip-content/).

MiSTerVision fetches segments once when an item starts, independently of playback preparation. Missing metadata leaves playback unchanged. Failed requests appear in diagnostics without interrupting playback. Invalid intervals and unknown types are ignored. Seeking or resuming into a segment shows its prompt again. Live TV and music do not offer segment skipping.

A skip uses the existing seek handoff without the repeated-press delay and preserves pause state. Credits skip to their supplied endpoint so a post-credits scene remains playable. A marker at the end of the video uses the same final-second safety margin as ordinary seeking. There is no automatic skipping or automatic next-episode action.

`media.SegmentSource` is an optional provider capability. Provider adapters translate metadata into `media.Segment` values. The browser owns request cancellation, `PlaybackController` chooses the current action, and the shared renderer draws the prompt for every overlay-capable output.

## Next episode

When an episode finishes, MiSTerVision offers **Play next episode** and **Back to episodes**. The preview shows the next episode’s title, series, season/episode number, and episode preview image with a dark gradient. Artwork loads through the existing cache without delaying the choices. If the preview image is unavailable, the screen uses the episode, season, or series backdrop supplied by the provider, then a plain background. The screen supports both 4:3 and 16:9 output and waits for a choice. There is no countdown or automatic playback. Selecting Play starts the next episode from the beginning. Back restores the completed episode's position in its list.

Plex and Jellyfin use the same flow, including episodes opened from Continue Watching. The lookup follows the server's season and episode order, crosses page and season boundaries, and includes watched episodes. At the end of a series, the prompt offers a return to the episode list. A failed lookup provides a return action without blocking playback or suggesting another series.

Stopping playback or encountering a playback error does not open the prompt. Explicit playlists and remote queues keep their existing advancement behavior. The browser resolves the next episode through `media.Catalog.List` while the current episode plays. The shared renderer displays the choice after the decoder closes.

## Video seeking

Seek presses accumulate toward a destination. With controls hidden, two quick presses reveal the destination overlay. With controls open, the destination stays in that menu. After 0.5 seconds without another press, the current decoder pauses and a replacement stream is prepared. A new seek during preparation cancels that replacement and returns to the destination preview for another 0.5 seconds.

After two seek presses or when resuming playback, one card shows the destination time and loading status. A thumbnail can appear inside the card while the stream loads. The time stays in place when the picture arrives. Jellyfin needs generated Trickplay images for the selected file. Plex needs generated video preview thumbnails. The browser fetches one preview at a time and keeps at most one decoded Jellyfin sheet for the playing file. On MiSTer, that sheet decodes at low CPU priority. If the image finishes after video resumes, nearby seeks can use the cached sheet. The seek keeps its 0.5-second deadline.

The last frame remains beneath Seeking/Loading until handoff. The replacement uses an explicit start offset and restores the latest user pause choice. Holding Left/Right repeats at a steady rate of about 250 milliseconds per step. Video keeps updating the destination and seeks 0.5 seconds after the last accepted step. Up/Down and track changes remain one action per press. Targets are clamped to the known duration, and seeking becomes available after the first position report. Back cancels playback. Music seeks within its running player instead of replacing the stream.

`PlaybackController` keeps user pause intent separate from decoder feedback. Each `playbackProcess` owns its command queue, so a seek replacement cannot consume commands left for the old decoder. Busy queues retry required pause/resume delivery on the browser tick.

On MiSTer, MPlayer reports the starting timestamp of each video stream. MiSTerVision subtracts that timestamp from the player clock before adding the requested seek or resume position. Subtitle cues and server progress therefore use time elapsed from the start of the title.

## Video options

SELECT/Tab opens Subtitles, Audio, and Picture. Left/Right changes tabs. Up/Down selects a row. Open applies the choice and closes the picker after success. Back or SELECT closes it without showing playback controls.

A failed change leaves the previous choice active. The active row has an asterisk.

### Picture modes

Original preserves the full encoded frame at its display aspect ratio. Zoom enlarges the center and crops edges to fill the configured screen aspect, either 4:3 or 16:9. Sources that already match the screen receive a fixed 4/3 enlargement, allowing removal of bars encoded inside the frame. Zoom does not detect black bars and also crops content without them. Picture changes happen in the player and do not request a larger server transcode.

MiSTer and inline Ghostty change picture mode within the running player, including while paused on the same frame. Controls and client-rendered subtitles keep their size. FFplay reloads recorded video at the current position for picture changes. Live TV in FFplay offers only Original.

### Subtitles and audio tracks

On a video preview, press X on the default controller or T on the keyboard to open **Playback Options**. If only the default audio is available and the item has no subtitles or alternate versions, the picker explains that there are no alternate tracks. Use Left/Right to switch tabs, Up/Down to highlight an option, and B or Enter to apply it. A or Esc returns to the preview. Play, Resume, Restart, and starting from a chapter apply the pending choices. The preview shows the language and role of saved or pending tracks above the buttons when they differ from the defaults. If you turn subtitles off in the picker, the preview confirms that change with **Subtitles off**. Leaving the preview discards pending choices. The picker shows the saved selection when the source still matches.

Audio lists Server default plus selectable server tracks. Subtitles includes Off. Audio changes and image subtitles such as PGS/VobSub request a new stream at the current position while preserving pause state. Changing or disabling server-burned subtitles also replaces the stream.

A **Version** tab appears when the item has multiple versions. It shows the source bitrate when the server reports it. The preview uses the selected file's duration when available. Each file keeps its own audio and subtitle choices, and the selection stays in effect through seeks and track changes. Plex picks a default using the [transcode limits](GO_PLEX.md#playback-and-limits). Plex shares resume progress across a title's versions. Jellyfin defaults to the selected library item's version. Choosing another Jellyfin cut loads that item's own resume position and chapters. While the cut loads, press Back to cancel and keep the current preview.

Jellyfin burns selected ASS and SSA tracks into the video to preserve positioned signs, styling, and karaoke timing. For ordinary text tracks, MiSTer and inline Ghostty download subtitles as SubRip and draw them through the shared overlay. Switching downloadable text tracks or Off normally needs no decoder restart. Plex embedded tracks require server burn-in and reload, while Plex sidecar text uses the shared overlay. A failed download keeps the previous text. FFplay requests server burn-in for text too, because shared overlay pixels cannot reach its separate window.

Client text uses the shared [Unicode caption renderer](GO_RENDERING.md#text-coverage), with font fallback, bidirectional layout, shaping, and up to three outlined lines. The client overlay draws plain text. With a downloadable text track selected in the Subtitles tab, LB/RB or J/L adjusts timing in 0.1-second steps within ±10 seconds. Timing changes last for the current playback session. Server-burned subtitles can be cropped by Zoom and have no client timing control.

### Remembered choices

Recorded-video picture, audio, and subtitle choices persist per server, user, and item under `playback` in the state directory. They survive seeks, restart-from-zero, and application restart. New items default to Original, server-default audio, and subtitles Off. Missing tracks fall back safely. A changed media source resets tracks while preserving picture mode. Only started playback and successful changes update saved choices.

Failed writes of picture, audio-track, and subtitle preferences retain the latest choices in memory. A later save retries the write, and shutdown makes a final attempt. [Diagnostics](GO_DIAGNOSTICS.md#events) records `playback.preferences-write` when enabled, without item identifiers or credentials. If the final write fails, those choices cannot survive application exit.

## Loading and buffering

A shared animated overlay covers stream preparation and decoder startup. MPlayer reports its first presented frame immediately. Decoders without that notification use position feedback. Cache-wait feedback shows Buffering over the retained frame. User pause suppresses waiting indicators. FFplay estimates buffering from three seconds without advancing position, and its indicator stays in the companion UI.

Video response headers have a 60-second timeout. Back and replacement seeks cancel pending stream requests. Stop returns to browsing after local decoder cleanup while final server reporting can finish asynchronously.

## Live TV

Selecting a channel tunes it directly. Stop, completion, or failure returns to that channel in the list. Jellyfin negotiates the tuner and transcode through `PlaybackInfo`. Plex discovers enabled DVR channels and tunes a separate consumer through its [Live TV adapter](GO_PLEX.md#live-tv). The client releases the tuner after stop or failure, including cancellation during negotiation. Live channels do not write movie resume or watched state.

MiSTer and inline Ghostty support Original/Zoom and locally decoded captions. Reopening a channel resets picture mode to Original and captions to Off. Live TV has no seeking or timeshift support.

Plex channels with selectable alternate tracks expose Select/Tab → Audio. A selection reloads at the live edge and preserves picture mode and captions. The adapter advertises this capability through `PreparedStream.LiveAudio` and validates `LiveRequest.AudioIndex` against fresh tuner metadata. Jellyfin Live TV audio selection is not implemented. The tested Jellyfin transcode exposed only one audio stream, even where another client exposed alternate broadcast audio.

### Closed captions

When caption data is available, press Select/Tab and select Subtitles → Closed captions. Off hides them immediately. Changes do not reopen the channel. Captions target the primary EIA-608 compatibility text carried in ATSC A53 video data. Full CEA-708 service selection, caption languages, and broadcast styling are not supported. No guide data is required.

MPlayer decodes caption side data from the existing video decoder. The libmpv helper exports decoded subtitle text. Both send complete text updates and clears to the shared overlay. FFplay does not export caption text.

## Transcode configuration

MiSTerVision requests a transcode that fits the playback display. Both Jellyfin and Plex preserve the source aspect ratio within that size. Interlaced output requests progressive frames with the full output height, then MiSTer handles interlaced presentation. Zoom continues to crop and enlarge the same stream locally.

The playback framebuffer and physical display aspect determine the request. A 640×240 4:3 CRT requests recorded video at up to 640×480 square pixels by default, the same limit as 640×480 interlaced output. For 240p output, the player scales the decoded image to 240 lines. A 16:9 recording fits the 640×480 limit at approximately 640×360. A 640×360 widescreen framebuffer requests up to 640×360. Servers may round encoder dimensions or retain smaller source dimensions.

For a lower decoding load on a 640×240 4:3 CRT, set `display.full_width_240p_video` to `false` to limit recorded video to 320×240. Live TV always uses the 320×240 limit on this framebuffer. Explicit server transcode caps apply in both cases.

Set optional caps under `server.transcode` in `settings.json` and restart. Explicit caps can reduce automatic dimensions but cannot enlarge them. The same fields apply to Jellyfin and Plex:

```json
{
  "server": {
    "provider": "jellyfin",
    "url": "http://your-jellyfin-server:8096",
    "transcode": {
      "max_width": 640,
      "max_height": 480,
      "video_bitrate": 8000000
    }
  }
}
```

| Limit | Default | Accepted range |
| --- | --- | --- |
| Maximum width | Automatic (`0` or omitted) | `0`, or a cap of 160–1920 pixels |
| Maximum height | Automatic (`0` or omitted) | `0`, or a cap of 120–1080 pixels |
| Video bitrate | 12,000,000 | 100,000–50,000,000 bits/sec |

Invalid JSON limits stop startup. Limits apply to recorded video and Live TV for both providers, not original music, photos, or UI dimensions. When `server` is absent, legacy Jellyfin `WIDTHxHEIGHT[@BITRATE]` lines remain supported. Live TV treats bitrate as a streaming budget, so negotiated video bitrate can be lower after audio overhead.

Existing explicit limits remain caps. Remove them or set them to `0` to use the playback display alone. Callers without display geometry retain the legacy 720×576 fallback. Audio, photos, picture controls, and frame-rate policy are unchanged.

Jellyfin video uses progressive MPEG-2 in MPEG-TS with stereo MP3 at 48 kHz. Recorded video caps at 30 fps for NTSC or 25 fps for PAL. 480i Live TV uses 30000/1001 fps. Target assembly supplies cadence through `playback.Timing` and square-pixel limits through `playback.Config.RecordedVideoSize` and `LiveVideoSize`. Preparation passes the size to each provider through `media.VideoRequest` or `media.LiveRequest`. A zero `playback.Timing` uses 30 fps. Current CRT targets select PAL or interlaced NTSC timing explicitly. The player does not force source speed. [Diagnostics](GO_DIAGNOSTICS.md#stream-details) separates requested transcode limits, server source metadata, and the stream properties identified by MPlayer. None of those values measures rendered frame rate.

## Streams and reporting

Go owns authenticated HTTP/TLS. Video reaches decoders through descriptor 3. Controllable music uses a private loopback proxy that forwards byte-range requests for the selected audio stream. Player arguments contain no server URL or credentials. Raw decoder diagnostics are discarded.

Shared playback uses `media.Playback` to prepare and open streams. Each server adapter owns transcode queries, reporting payloads, and tuner release. `media.PreparedStream` binds reporting and cleanup to one attempt. Both adapters pass original audio streams through for music and use shared saved playback choices. See the [media service boundaries](GO_RENDERING.md#media-services).

The Jellyfin implementation groups [preparation and subtitles](../internal/jellyfin/playback.go), [HTTP streaming](../internal/jellyfin/stream.go), [progress reporting](../internal/jellyfin/reporting.go), and [Live TV ownership](../internal/jellyfin/live.go) by responsibility. Both streaming operations validate same-origin URLs. Video allows 60 seconds for response headers and uses a dedicated connection. Audio reuses pooled connections with a 15-second header timeout. Neither imposes a total timeout on the media body.

Session start follows position feedback. Progress and resume updates run every ten seconds and on pause changes. Successful completion near the known end marks recorded video watched. Cancellation does not newly mark it watched, and startup failure preserves its resume position. Final stop/save requests have a five-second deadline. Shutdown waits for bounded outstanding cleanup.

## MiSTer menu music

The optional MiSTer BGM service is separate from music played through Jellyfin or Plex. At startup, the native target contacts `/tmp/bgm.sock` and stops an enabled random/loop playlist. After cleanup, it sends Play only if its earlier Stop was delivered. Restoration does not retain an exact track position. Missing services and command failures leave the client usable.

This behavior has automated socket tests. I do not use the add-on, so restoration still needs testing on hardware that runs it. Ghostty does not contact BGM. [Navigation sounds](GO_CONFIGURATION.md#navigation-sounds) release the audio device before all media playback.

For implementation ownership and native timing constraints, see [architecture](GO_RENDERING.md#external-player-ownership). For remote queues and repeat modes, see [remote control](GO_REMOTE.md).
