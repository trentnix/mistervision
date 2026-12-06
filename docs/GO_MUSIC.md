# Music and visual backgrounds

Selecting a track within an album starts album playback and advances in order, including across pages. Shoulder buttons or brackets change tracks immediately. Left/Right or J/L seek ten seconds. Up/Down toggles controls. Open pauses or resumes and briefly shows the matching icon in the upper right, and Back returns to the album while the song keeps playing. See [playback controls](GO_PLAYBACK.md#playback-controls).

## Gapless playback on MiSTer

Natural playback can continue between album tracks and prepared music queue entries without closing the audio device. While the current track plays, MPlayer opens one upcoming track through the selected server and decodes its first samples. On MiSTer, music uses the FPGA audio queue to time the track display and keep the delay on stop short. Repeat and shuffle update the upcoming track, while manual track changes use the normal player handoff. If the next stream is late or fails to start during the handoff, the queue opens the next track in a fresh player. Gaps encoded into the source audio remain audible.

## Browsing an album during playback

At the music library root, press Y on the controller or O on the keyboard to switch between artists and albums. MiSTerVision remembers the view across launches. Inside an album, the same button plays the whole album from the first track in disc and track order. Follow the on-screen hint if your controller uses a different mapping.

The album list marks the current track with **Now Playing**. On that track, **Return to player** opens the player at the same position. On another track, **Play** starts that song. Leaving the album stops playback.

Select/Tab opens **Playback** from the player or the playing album’s track list. **Repeat** cycles through Off, All, and One. **Shuffle** changes upcoming tracks in the current queue. Turning it off restores their original order.

Albums and playlists can load up to 10,000 entries for playback settings. Back cancels a pending lookup.

Jellyfin remote queues also support shuffle and repeat. See [remote control](GO_REMOTE.md).

## Browse by genre

Open a music library, then press X on the default controller or G on the keyboard to open **Genres**. If the server has no album genres for the library, the action is hidden. Select a genre to filter the current view. The heading shows the active genre. Y or O still switches between matching artists and albums. Opening an artist shows that artist’s albums in the selected genre. To clear the filter, reopen Genres and press X or G again for **Show all artists** or **Show all albums**, or choose **All genres**. If the filtered list is empty, the same shortcut is available directly from that list. Back closes the picker without changing the filter. Returning to the carousel clears it. Each server supplies the genre names and matching albums.

## Jump by letter

On MiSTer, tap Left or Right in the artist or album index to page through the list. Hold either direction for about two seconds to open **Jump to letter**. Keep holding to move through populated letters. Release to select the first item under the displayed letter.

## Built-in backgrounds

On widescreen displays, artist and album artwork and music playback backgrounds fill the display. Animated backgrounds use the same proportional center crop as the carousel. Album artwork and controls keep their centered layout. Bold white track information sits at the lower left in artist, quoted song title, and album order. Timing aligns with the right edge of the progress bar. Effects render at logical resolution before scaling, so higher HDMI resolution does not increase effect simulation work.

X/O cycles backgrounds and briefly shows the selected name. Y/I shows or hides the artist, song, album, elapsed time, duration, and progress bar during playback. Artwork and effects keep their positions. Track info starts visible. Both choices carry over across tracks until the app closes.

| Background | Behavior |
| --- | --- |
| Artist Background | Shows a full-screen backdrop behind the centered album cover or artist portrait. Available when both images exist. |
| None | Shows one centered image on black. The player prefers the album cover, then the track sleeve, artist portrait, or backdrop. |
| EQ Bars | 21 columns show bass on the left and treble on the right. A thin green line stays visible during silence. Quiet passages light only a few segments. Stronger bands climb through green, yellow, orange, and red. |

The player starts on the first available artwork layout. If the track has no artwork, it starts on EQ Bars. You can still choose None for a plain screen with track information.

## Configuration

`music_visuals` in `settings.json` controls appearance, not volume or playback bindings. Omitted fields use defaults. Settings load at startup. See [configuration](GO_CONFIGURATION.md) for legacy aliases and overrides.

| Field | Default and limits |
| --- | --- |
| `default_background` | `Artist Background`. You can also name a configured preset. |
| `backgrounds` | Built-in cycle. A custom cycle contains 1–16 presets. |
| Preset `name` | Unique label, 1–32 characters. |
| `type` | `none`, `starfield`, `rain`, `nebula`, `spinning`, `eq-bars`, `sprites`, or `image`. |
| `speed` | 1. Range 0.1–4. |
| `density` | 40. Range 1–128. Sprite formations use at most 15. |
| `intensity` | 0.65. Range 0–1. Does not dim album art. |
| `color` | Optional hexadecimal RGB color for procedural effects. |
| `files` | Paths for image/sprite presets, relative to the settings file unless absolute. |
| `fps` | 12. Range 1–60 for still-image sequences. GIFs use their own delays. |

```json
{
  "music_visuals": {
    "default_background": "Night",
    "backgrounds": [
      {
        "name": "Night",
        "type": "image",
        "files": [
          "music/night.gif"
        ],
        "intensity": 0.5
      },
      {
        "name": "Green stars",
        "type": "starfield",
        "color": "#70dd90",
        "speed": 0.5,
        "density": 24
      },
      {
        "name": "Off",
        "type": "none"
      }
    ]
  }
}
```

Image presets fit PNG, JPEG, or GIF without stretching. Widescreen presentation crops the background to fill the display. Multiple paths play in order. Sprite presets repeat their sequence across moving sprites. Video backgrounds are not supported. A new procedural effect requires a `musicviz.Effect` implementation.

Files are limited to 4 MiB and 1024 pixels per axis. A preset allows at most 128 decoded frames. GIFs must fit within 32 MiB before resizing, and the full decoded asset library is limited to 32 MiB. Backgrounds shrink to at most 640 pixels on the longest side, sprites to 96 pixels.

Assets load on a worker at first selection and remain cached for the session. Invalid settings disable backgrounds with a notice. A failed custom asset displays “Background unavailable. Check music assets.” Another preset can still be selected, and music remains playable.

## Audio-reactive effects

MPlayer exports a small PCM window sampled at 20 Hz. The Ghostty libmpv helper samples a mono side branch of the playing stream and reports stereo levels. Both paths measure the same 21 frequency bands from decoded audio. The bars use the latest measurement without a peak hold or an extra smoothing delay. FFplay has no audio-level feedback. MiSTerVision does not display separate audio meters beside the track information. Background effects can still draw audio-reactive elements. The retired `show_audio_meters` setting and its `meters` alias are accepted but have no effect.
