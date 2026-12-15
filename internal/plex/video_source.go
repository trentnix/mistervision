package plex

import "mistervision/internal/media"

// PreferredVideoSource favors the smallest version that can fill its
// aspect-preserving fit inside the transcode limit. If all known versions
// are smaller, it chooses the one that needs the least enlargement.
func (c *Client) PreferredVideoSource(item media.Item, size media.VideoSize) string {
	target := size.Capped(c.Config.MaxWidth, c.Config.MaxHeight)
	if target.Width <= 0 || target.Height <= 0 {
		return ""
	}
	var best string
	var bestFit videoSourceFit
	for _, source := range item.MediaSources {
		width, height := source.VideoSize.Width, source.VideoSize.Height
		if width <= 0 || height <= 0 {
			continue
		}
		fit := videoSourceFit{
			coverage: max(float64(width)/float64(target.Width), float64(height)/float64(target.Height)),
			pixels:   float64(width) * float64(height),
		}
		if fit.betterThan(bestFit) {
			best, bestFit = source.ID, fit
		}
	}
	return best
}

type videoSourceFit struct {
	coverage float64 // Reciprocal of the scale to fit the target while keeping the aspect ratio.
	pixels   float64 // Encoded pixels per frame approximate the server's decode work.
}

func (f videoSourceFit) betterThan(other videoSourceFit) bool {
	if f.coverage >= 1 {
		return other.coverage < 1 || f.pixels < other.pixels
	}
	return f.coverage > other.coverage
}
