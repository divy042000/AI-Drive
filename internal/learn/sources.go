package learn

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/divy042000/AI-Drive/internal/projects"
)

// EpisodeGap is the pause that ends one stretch of work and starts another.
const EpisodeGap = 30 * time.Minute

var absWindows = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// fileTools are the agent tools whose input names a file the agent opened or changed.
var fileTools = map[string]bool{"Read": true, "Edit": true, "Write": true, "NotebookEdit": true, "MultiEdit": true}

// keep reports whether a path is a real user file worth remembering: absolute, and not machine-made.
func keep(p string) bool {
	if !absWindows.MatchString(p) {
		return false
	}
	low := strings.ToLower(filepath.ToSlash(p))
	if strings.Contains(low, "/appdata/local/temp/") || strings.Contains(low, "/appdata/") {
		return false
	}
	return !projects.IgnoredPath(p)
}

// episodes splits one session's events into stretches of work separated by pauses of EpisodeGap.
func episodes(session string, evs []Event) []Event {
	sort.Slice(evs, func(i, j int) bool { return evs[i].TS < evs[j].TS })
	n, last := 0, int64(0)
	for i := range evs {
		if i > 0 && evs[i].TS-last > int64(EpisodeGap/time.Second) {
			n++
		}
		last = evs[i].TS
		evs[i].Episode = session + "#" + strconv.Itoa(n)
	}
	return evs
}

type transcriptLine struct {
	SessionID string `json:"sessionId"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Input struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"input"`
}

// ReadClaudeTranscripts reads the files an agent opened or changed from Claude Code's session
// transcripts. It looks only at tool calls that name a file (path and time); message text and
// tool results are never kept. since limits the read to recent sessions (zero time = all).
func ReadClaudeTranscripts(root string, since time.Time) ([]Event, error) {
	bySession := map[string][]Event{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable folders are skipped
		}
		if d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		if info, err := d.Info(); err == nil && !since.IsZero() && info.ModTime().Before(since) {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 256<<20)
		for sc.Scan() {
			line := sc.Bytes()
			if !bytes.Contains(line, []byte(`"tool_use"`)) {
				continue
			}
			var tl transcriptLine
			if json.Unmarshal(line, &tl) != nil || tl.SessionID == "" || len(tl.Message.Content) == 0 || tl.Message.Content[0] != '[' {
				continue
			}
			ts, err := time.Parse(time.RFC3339Nano, tl.Timestamp)
			if err != nil || (!since.IsZero() && ts.Before(since)) {
				continue
			}
			var blocks []contentBlock
			if json.Unmarshal(tl.Message.Content, &blocks) != nil {
				continue
			}
			for _, b := range blocks {
				if b.Type != "tool_use" || !fileTools[b.Name] {
					continue
				}
				fp := b.Input.FilePath
				if fp == "" {
					fp = b.Input.NotebookPath
				}
				if fp == "" || !keep(fp) {
					continue
				}
				bySession[tl.SessionID] = append(bySession[tl.SessionID],
					Event{Path: filepath.Clean(filepath.FromSlash(fp)), TS: ts.Unix(), Source: "claude-code"})
			}
		}
		return nil
	})
	var out []Event
	for session, evs := range bySession {
		out = append(out, episodes(session, evs)...)
	}
	return out, err
}

// ReadRecent reads Windows' "Recent" shortcuts: each one is a document the user opened, and the
// shortcut file's own time is when. Shortcuts made within two hours of each other share an episode.
func ReadRecent(dir string) ([]Event, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		target, ok := ParseLNKTarget(b)
		if !ok || !keep(target) {
			continue
		}
		ts := info.ModTime().Unix()
		out = append(out, Event{Path: filepath.Clean(target), TS: ts, Episode: "recent#" + strconv.FormatInt(ts/7200, 10), Source: "recent"})
	}
	return out, nil
}

// ParseLNKTarget returns the local path a Windows shortcut (.lnk) points to.
// It reads only the fixed header and the LinkInfo block; anything malformed returns false.
func ParseLNKTarget(b []byte) (string, bool) {
	if len(b) < 0x4C || binary.LittleEndian.Uint32(b) != 0x4C {
		return "", false
	}
	flags := binary.LittleEndian.Uint32(b[0x14:])
	off := 0x4C
	if flags&0x1 != 0 { // HasLinkTargetIDList
		if off+2 > len(b) {
			return "", false
		}
		off += 2 + int(binary.LittleEndian.Uint16(b[off:]))
	}
	if flags&0x2 == 0 || off+0x1C > len(b) { // HasLinkInfo
		return "", false
	}
	li := b[off:]
	size := int(binary.LittleEndian.Uint32(li))
	if size < 0x1C || size > len(li) {
		return "", false
	}
	li = li[:size]
	headerSize := int(binary.LittleEndian.Uint32(li[4:]))
	if binary.LittleEndian.Uint32(li[8:])&0x1 == 0 { // no local base path (a network target)
		return "", false
	}
	cstr := func(o int) string {
		if o <= 0 || o >= len(li) {
			return ""
		}
		end := bytes.IndexByte(li[o:], 0)
		if end < 0 {
			return ""
		}
		return string(li[o : o+end])
	}
	ustr := func(o int) string {
		if o <= 0 || o+2 > len(li) {
			return ""
		}
		var u []uint16
		for i := o; i+1 < len(li); i += 2 {
			c := binary.LittleEndian.Uint16(li[i:])
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		return string(utf16.Decode(u))
	}
	base := cstr(int(binary.LittleEndian.Uint32(li[16:])))
	suffix := cstr(int(binary.LittleEndian.Uint32(li[24:])))
	if headerSize >= 0x24 && len(li) >= 0x24 {
		if u := ustr(int(binary.LittleEndian.Uint32(li[28:]))); u != "" {
			base = u
		}
		if u := ustr(int(binary.LittleEndian.Uint32(li[32:]))); u != "" {
			suffix = u
		}
	}
	if base == "" {
		return "", false
	}
	return base + suffix, true
}
