package plex

import (
	"encoding/json"
	"testing"

	"mistervision/internal/media"
)

func TestPreferredVideoSource(t *testing.T) {
	var details metadata
	if err := json.Unmarshal([]byte(`{"type":"movie","Media":[
		{"width":3840,"height":2160,"Part":[{"id":"83"}]},
		{"width":720,"height":480,"Part":[{"id":"84"}]},
		{"Part":[{"id":"85","Stream":[{"streamType":1,"width":320,"height":240}]}]},
		{"width":1920,"height":1080,"Part":[{"id":"86"}]},
		{"width":640,"height":360,"Part":[{"id":"87"},{"id":"88"}]},
		{"width":640,"Part":[{"id":"89"}]},
		{"width":1920,"height":1080,"Part":[{"id":"90"}]},
		{"width":640,"height":360,"Part":[{"id":"91"}]}
	]}`), &details); err != nil {
		t.Fatal(err)
	}
	item := details.item()
	sd, wide, hd := media.VideoSize{Width: 640, Height: 480}, media.VideoSize{Width: 640, Height: 360}, media.VideoSize{Width: 1280, Height: 720}
	for _, tc := range []struct {
		name string
		size media.VideoSize
		cfg  Config
		item media.Item
		want string
	}{
		{"240p matches SD file", media.VideoSize{Width: 320, Height: 240}, Config{}, item, "2:85"},
		{"480i fits widescreen without stretching", sd, Config{}, item, "7:91"},
		{"multipart source excluded", wide, Config{}, item, "7:91"},
		{"720p picks nearest sufficient source", hd, Config{}, item, "3:86"},
		{"server caps apply before ranking", hd, Config{MaxWidth: 320, MaxHeight: 240}, item, "2:85"},
		{"unknown dimensions keep server default", sd, Config{}, media.Item{MediaSources: item.MediaSources[4:5]}, ""},
		{"undersized sources choose least enlargement", hd, Config{}, media.Item{MediaSources: item.MediaSources[1:3]}, "1:84"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (&Client{Config: tc.cfg}).PreferredVideoSource(tc.item, tc.size); got != tc.want {
				t.Errorf("source = %q, want %q", got, tc.want)
			}
		})
	}
}
