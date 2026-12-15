package rendering

// TrackSummary describes the audio and subtitle choices pending on a preview.
// Empty labels leave the confirmation line hidden.
type TrackSummary struct {
	Audio, Subtitles string
}

// TrackRow is one display choice. Index is a server stream index or picture mode.
type TrackRow struct {
	Index  int
	Label  string
	Detail string // Optional right-aligned text, such as a version's bitrate.
	Active bool
}

// TrackMenu is an immutable render snapshot, independent of the input device.
type TrackMenu struct {
	Tabs          []string // Nil uses Subtitles, Audio, and Picture.
	Tab, Selected int
	Rows          []TrackRow
	Delay         string
	Message       string
}
