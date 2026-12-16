// Package displaymode owns session-scoped MiSTer display changes. It selects
// an optional interlaced core or a bounded framebuffer before the client opens
// the display, then restores Menu after the child exits.
package displaymode

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mistervision/internal/settings"
	"mistervision/internal/ui"
)

// Config selects native output at startup. Defaults preserve CRT rasters and
// bound software rendering on other outputs. Interlaced uses the bundled core.
type Config struct {
	// SafeMargin reserves additional UI space inside the full video frame.
	SafeMargin ui.Insets `json:"safe_margin"`
	// SubtitleVerticalOffset moves client-drawn captions by signed logical pixels.
	SubtitleVerticalOffset int `json:"subtitle_vertical_offset"`
	// Interlaced loads the supported standalone core for this application run.
	Interlaced bool `json:"interlaced"`
	// FullWidth240pVideo requests extra horizontal detail for recorded video on a 640×240 4:3 output. It defaults to true.
	FullWidth240pVideo bool `json:"full_width_240p_video"`
	// AspectRatio describes the screen, independently of the media aspect ratio.
	// Empty and auto preserve known CRT modes and otherwise assume square pixels.
	AspectRatio string `json:"aspect_ratio"`
	// FramebufferMaxWidth and FramebufferMaxHeight bound software rendering on
	// non-CRT outputs. Zero selects 640 and 480. Native CRT rasters are preserved.
	FramebufferMaxWidth  int `json:"framebuffer_max_width"`
	FramebufferMaxHeight int `json:"framebuffer_max_height"`
}

// Load reads legacy display settings. A missing file selects conservative defaults.
func Load(path string) (Config, error) { return Parse(settings.Read(path, 4096, false)) }

// Parse validates the display section before any hardware changes occur.
func Parse(source settings.Section) (Config, error) {
	c := Config{FullWidth240pVideo: true}
	if err := source.Decode(&c); err != nil {
		return c, fmt.Errorf("display configuration %s: %w", source.Path, err)
	}
	if (c.FramebufferMaxWidth != 0 && (c.FramebufferMaxWidth < 320 || c.FramebufferMaxWidth > 1920)) ||
		(c.FramebufferMaxHeight != 0 && (c.FramebufferMaxHeight < 240 || c.FramebufferMaxHeight > 1080)) {
		return Config{}, errors.New("display framebuffer limits must be 320–1920 pixels wide and 240–1080 pixels high")
	}
	m := c.SafeMargin
	if m.Left < 0 || m.Left > 64 || m.Right < 0 || m.Right > 64 || m.Top < 0 || m.Top > 16 || m.Bottom < 0 || m.Bottom > 16 {
		return Config{}, errors.New("display safe_margin must be 0–64 pixels per horizontal edge and 0–16 per vertical edge")
	}
	switch c.AspectRatio {
	case "", "auto", "4:3", "16:9":
	default:
		return Config{}, errors.New("display aspect_ratio must be auto, 4:3, or 16:9")
	}
	return c, nil
}

const coreName = "MiSTerVisionInterlaced"
const coreVersion = "v0.0.1-mistervision-yc2"
const coreSize = 2488488
const coreSHA256 = "24baa391734c04d66c937fb7abfa6b4b9f6548b49b21d66abbb6726d027a7fa8"
const blockStart = "; BEGIN MiSTerVision interlaced output"
const blockEnd = "; END MiSTerVision interlaced output"

// withoutManagedBlock removes only a single, complete block belonging to this
// core. Ambiguous markers or another section inside it must leave the INI intact.
func withoutManagedBlock(data []byte, begin, end, core string) (string, error) {
	text := string(data)
	section := "[" + core + "]"
	invalid := fmt.Errorf("invalid %s INI block: check the BEGIN and END markers and section header", core)
	start, stop := -1, -1
	offset := 0
	header := false
	for line := range strings.Lines(text) {
		value := strings.TrimSpace(line)
		content := iniContent(line)
		switch {
		case value == begin:
			if start >= 0 {
				return "", invalid
			}
			start = offset
		case value == end:
			if !header || stop >= 0 {
				return "", invalid
			}
			stop = offset + len(line)
		case start >= 0 && stop < 0:
			if strings.HasPrefix(content, "[") || strings.HasPrefix(content, "+") {
				if header || !strings.EqualFold(content, section) {
					return "", invalid
				}
				header = true
			} else if !header && content != "" {
				return "", invalid
			}
		case strings.HasPrefix(content, "["):
			name, _, _ := strings.Cut(content[1:], "]")
			if strings.EqualFold(name, core) {
				return "", fmt.Errorf("%s INI section already exists outside the managed block", core)
			}
		}
		offset += len(line)
	}
	if start >= 0 {
		if stop < 0 {
			return "", invalid
		}
		text = text[:start] + text[stop:]
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, nil
}

// CoreConfig preserves existing INI text and adds an isolated MGL-name section.
// The section is inert for the ordinary Menu core and other applications.
// Color encoding and sync settings are inherited from the active INI profile.
func CoreConfig(data []byte) ([]byte, error) {
	text, err := withoutManagedBlock(data, blockStart, blockEnd, coreName)
	if err != nil {
		return nil, err
	}
	values := menuSettings([]byte(text), coreName)
	if mode := values["vga_mode"]; mode != "" {
		if mode != "rgb" && mode != "ypbpr" && mode != "svideo" && mode != "cvbs" {
			return nil, errors.New("interlaced output requires vga_mode=rgb, ypbpr, svideo, or cvbs")
		}
	}
	// The pinned core needs a double-height framebuffer for every color encoding.
	// It converts the forced-scandoubler timing into 15 kHz interlaced output.
	block := fmt.Sprintf("%s\n[%s]\nmain=MiSTer\ndirect_video=1\nforced_scandoubler=1\nfb_size=1\nfb_terminal=1\nlog_file_entry=1\n%s\n", blockStart, coreName, blockEnd)
	return []byte(text + block), nil
}

// prepareCore verifies the bitstream, preserves existing INI settings, and
// writes the launch descriptor. The returned path is ready for Main to load.
func prepareCore(directory string, consoleMode bool) (string, error) {
	const root = "/media/fat"
	core := filepath.Join(directory, "InterlacedMenu.rbf")
	info, statErr := os.Stat(core)
	if statErr != nil {
		return "", fmt.Errorf("install standalone InterlacedMenu.rbf %s at %s: %w", coreVersion, core, statErr)
	}
	if info.Size() != coreSize {
		return "", fmt.Errorf("unsupported interlaced core: install InterlacedMenu.rbf %s", coreVersion)
	}
	bitstream, readErr := os.ReadFile(core)
	if readErr != nil {
		return "", readErr
	}
	if fmt.Sprintf("%x", sha256.Sum256(bitstream)) != coreSHA256 {
		return "", fmt.Errorf("interlaced core checksum does not match %s", coreVersion)
	}
	// MGL resolves RBF paths relative to the SD card root, not the descriptor.
	relative, err := filepath.Rel(root, core)
	if err != nil || strings.HasPrefix(relative, "..") || strings.ContainsAny(relative, "<&>\r\n") {
		return "", errors.New("interlaced core must be inside /media/fat with an XML-safe path")
	}
	ini, err := activeINIPath(consoleMode)
	if err != nil {
		return "", err
	}
	if err := configureINI(ini, directory, "interlaced", CoreConfig); err != nil {
		return "", err
	}
	mgl := filepath.Join(directory, "Interlaced.mgl")
	xml := "<mistergamedescription><rbf>" + strings.TrimSuffix(relative, ".rbf") + "</rbf><setname>" + coreName + "</setname></mistergamedescription>\n"
	if err := replace(mgl, []byte(xml)); err != nil {
		return "", err
	}
	return mgl, nil
}

// replace publishes a complete file before it can be read during a core load.
func replace(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mistervision-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	// Make the published name durable before callers modify a file it backs up.
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

func iniContent(line string) string {
	content, _, _ := strings.Cut(line, ";")
	return strings.TrimSpace(content)
}

// menuSettings reads matching global, Menu, and named-core sections in file
// order. Like Main_MiSTer, wildcard sections use prefix matching and + sections
// can include a core in a group without disabling an already matched group.
// Display timings are retained as text rather than interpreted here.
func menuSettings(data []byte, names ...string) map[string]string {
	values := map[string]string{}
	section := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = iniContent(line)
		if strings.HasPrefix(line, "[") {
			section = MatchMenuSection(line[1:], names...)
			continue
		}
		if strings.HasPrefix(line, "+") {
			if section == "" {
				section = MatchMenuSection(line[1:], names...)
			}
			continue
		}
		if section != "" {
			if key, value, ok := strings.Cut(line, "="); ok {
				values[strings.ToLower(strings.TrimSpace(key))] = strings.ToLower(strings.TrimSpace(value))
			}
		}
	}
	return values
}
