// Package format turns search results into short text, sized for AI agents.
package format

import (
	"fmt"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
)

// MaxChars is the default size cap of one answer: about 1,500 tokens
// (roughly four characters per token).
const MaxChars = 6000

// Size writes a byte count in a short human form.
func Size(b int64) string {
	switch {
	case b < 1024:
		return fmt.Sprintf("%dB", b)
	case b < 1<<20:
		return fmt.Sprintf("%.0fKB", float64(b)/1024)
	case b < 1<<30:
		return fmt.Sprintf("%.1fMB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%.1fGB", float64(b)/(1<<30))
}

// Line is the one-line form of a node: path, size or kind, modified date.
func Line(n store.Node) string {
	date := time.Unix(n.Modified, 0).Format("2006-01-02")
	switch n.Kind {
	case store.KindDir:
		return fmt.Sprintf("%s\\ | dir | %s", n.Path, date)
	case store.KindLink:
		return fmt.Sprintf("%s | link | %s", n.Path, date)
	}
	return fmt.Sprintf("%s | %s | %s", n.Path, Size(n.Size), date)
}

// Result formats a page, cutting it to maxChars. It returns the text and the
// offset to continue from ("" cursor when there is nothing more).
func Result(p query.Page, maxChars int) (text string, nextOffset int, more bool) {
	if maxChars <= 0 {
		maxChars = MaxChars
	}
	if len(p.Items) == 0 {
		return "No matches.", 0, false
	}
	var sb strings.Builder
	used := 0
	shown := 0
	for i, n := range p.Items {
		line := Line(n) + "\n"
		if used+len(line) > maxChars && shown > 0 {
			break
		}
		sb.WriteString(line)
		used += len(line)
		shown = i + 1
	}
	more = p.More || shown < len(p.Items)
	nextOffset = p.NextOffset
	if shown < len(p.Items) {
		nextOffset = p.ItemNext[shown-1]
	}
	return strings.TrimRight(sb.String(), "\n"), nextOffset, more
}
