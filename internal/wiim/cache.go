package wiim

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// The addresses of the speakers found last time are cached, so one-off
// commands (`wiim vol +5`) can skip the ~1.5 s network scan.

func cachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "wiim-tui-controller", "speakers.json")
}

func LoadCachedHosts() []string {
	p := cachePath()
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var hosts []string
	_ = json.Unmarshal(b, &hosts)
	return hosts
}

func SaveCachedHosts(speakers []Speaker) {
	p := cachePath()
	if p == "" || len(speakers) == 0 {
		return
	}
	hosts := make([]string, 0, len(speakers))
	for _, s := range speakers {
		hosts = append(hosts, s.Host)
	}
	b, _ := json.Marshal(hosts)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, b, 0o644)
}
