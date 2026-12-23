package stremio

// AIOStreams is the third source: one add-on that asks many others
// (Torrentio, Comet, MediaFusion, ...) and filters and sorts the results with
// the user's own rules. The config is made on an AIOStreams instance's setup
// page; media-player only keeps the add-on link it gives
// (https://host/stremio/<uuid>/<encrypted password>/manifest.json).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// AIOStreamsSetupURL is the public instance's setup page.
const AIOStreamsSetupURL = "https://aiostreams.elfhosted.com/stremio/configure"

// AIOStore keeps the AIOStreams link in <data>/stremio/aiostreams.json. The
// link carries the config's password, so the file is 0600 and the link is
// never sent to the web UI (only its host).
type AIOStore struct {
	path string
	mu   sync.Mutex
	base string
}

func NewAIOStore(dataDir string) *AIOStore {
	s := &AIOStore{path: filepath.Join(dataDir, "stremio", "aiostreams.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		var f struct {
			Base string `json:"base"`
		}
		if json.Unmarshal(b, &f) == nil {
			s.base = f.Base
		}
	}
	return s
}

// Base is the add-on URL without /manifest.json ("" when not set up).
func (s *AIOStore) Base() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base
}

// Host is what the UI shows for the saved link.
func (s *AIOStore) Host() string {
	if u, err := url.Parse(s.Base()); err == nil {
		return u.Host
	}
	return ""
}

// Set saves base ("" removes the link).
func (s *AIOStore) Set(base string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if base == "" {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		s.base = ""
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]string{"base": base})
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.base = base
	return nil
}

// ParseAIOStreamsURL turns a pasted add-on link (https:// or stremio://, with
// or without /manifest.json) into the base URL the stream requests use.
func ParseAIOStreamsURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(raw, "stremio://"); ok {
		raw = "https://" + rest
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("paste the add-on link AIOStreams gives you (https://…/manifest.json)")
	}
	u.RawQuery, u.Fragment = "", ""
	p := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/manifest.json")
	if p == "" || p == "/stremio" || strings.HasSuffix(p, "/configure") {
		return "", errors.New("that is the setup page; save your config there, then copy the add-on link (it ends in /manifest.json)")
	}
	u.Path = p
	return u.String(), nil
}

// CheckAIOStreams fetches the manifest and makes sure the add-on has streams.
func (c *Client) CheckAIOStreams(ctx context.Context, base string) error {
	var m struct {
		Name      string            `json:"name"`
		Resources []json.RawMessage `json:"resources"`
	}
	if err := c.getJSON(ctx, base+"/manifest.json", 0, &m); err != nil {
		return fmt.Errorf("could not read the add-on: %v", err)
	}
	for _, r := range m.Resources {
		var name string
		if json.Unmarshal(r, &name) != nil {
			var obj struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(r, &obj)
			name = obj.Name
		}
		if name == "stream" {
			return nil
		}
	}
	return fmt.Errorf("%q has no streams; check the config on the setup page", m.Name)
}

// ErrNoAIOStreams: AIOStreams was picked but no link is saved.
var ErrNoAIOStreams = errors.New("AIOStreams isn't set up yet: paste your AIOStreams add-on link first")
