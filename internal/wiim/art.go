package wiim

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif" // decoders for album art
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
)

// AlbumArt downloads a cover image (JPEG, PNG or GIF, up to 5 MB) from the
// address in MetaInfo.ArtURL. Streaming services link to their own servers;
// local sources may link to the speaker itself, whose certificate is
// self-signed, so this uses the same lenient client as the speaker API.
func (c *Client) AlbumArt(ctx context.Context, url string) (image.Image, error) {
	if !IsWebURL(url) {
		return nil, fmt.Errorf("no album art address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("album art: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	// Check the size first: a small file can claim to be enormous, and
	// decoding it would take gigabytes of memory.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxArtSide || cfg.Height > MaxArtSide {
		return nil, fmt.Errorf("album art too large (%d×%d)", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// MaxArtSide is the largest cover width or height AlbumArt accepts.
const MaxArtSide = 4096

// IsWebURL reports whether s is an http(s) address.
func IsWebURL(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}
