package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var transcriptDimStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#666666"))

// TranscriptViewport displays scrollable transcript text with auto-scroll.
type TranscriptViewport struct {
	viewport   viewport.Model
	committed  string // accumulated committed text
	partial    string // current partial text (shown dim)
	cursor     string // styled single-cell VU cursor at the insertion point
	autoScroll bool
	width      int
	height     int
}

// NewTranscriptViewport creates a new TranscriptViewport with the given dimensions.
func NewTranscriptViewport(width, height int) TranscriptViewport {
	vp := viewport.New(width, height)
	return TranscriptViewport{
		viewport:   vp,
		autoScroll: true,
		width:      width,
		height:     height,
	}
}

// AppendCommitted appends text to the committed transcript, clears partial,
// rebuilds viewport content, and scrolls to bottom if autoScroll is enabled.
func (t *TranscriptViewport) AppendCommitted(text string) {
	if t.committed != "" {
		text = t.committed + " " + text
	}
	t.setText(text, "")
}

// SetPartial sets the current partial (in-progress) text shown in dim style.
func (t *TranscriptViewport) SetPartial(text string) {
	t.setText(t.committed, text)
}

func (t *TranscriptViewport) setText(committed, partial string) {
	if t.committed == committed && t.partial == partial {
		return
	}
	t.committed, t.partial = committed, partial
	t.rebuildContent()
}

// SetCursor sets the styled single-cell VU cursor appended at the text
// insertion point and rebuilds content. No-ops when the cursor is unchanged,
// so the 30fps tick only pays for a rebuild when the level actually moved.
func (t *TranscriptViewport) SetCursor(cursor string) {
	if t.cursor == cursor {
		return
	}
	t.cursor = cursor
	t.rebuildContent()
}

// SetSize updates the viewport dimensions and rebuilds content.
func (t *TranscriptViewport) SetSize(width, height int) {
	if t.setBounds(width, height) {
		t.rebuildContent()
	}
}

func (t *TranscriptViewport) setBounds(width, height int) bool {
	if t.width == width && t.height == height {
		return false
	}
	t.width, t.height = width, height
	t.viewport.Width, t.viewport.Height = width, height
	return true
}

// Update delegates to the underlying viewport and manages auto-scroll state.
func (t TranscriptViewport) Update(msg tea.Msg) (TranscriptViewport, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyEnd {
		t.autoScroll = true
		t.viewport.GotoBottom()
		return t, nil
	}
	var cmd tea.Cmd
	t.viewport, cmd = t.viewport.Update(msg)
	t.autoScroll = t.viewport.AtBottom()
	return t, cmd
}

func (t TranscriptViewport) View() string {
	return t.viewport.View()
}

// IsAutoScroll returns whether auto-scroll is currently engaged.
func (t TranscriptViewport) IsAutoScroll() bool {
	return t.autoScroll
}

// rebuildContent rebuilds the viewport content from committed + partial text.
func (t *TranscriptViewport) rebuildContent() {
	t.setContent(wrapTranscript(t.committed, t.partial, t.width, t.cursor))
}

func (t *TranscriptViewport) setContent(content string) {
	t.viewport.SetContent(content)
	if t.autoScroll || t.viewport.PastBottom() {
		t.viewport.GotoBottom()
	}
}

// wrapTranscript wraps by terminal cells and keeps the cursor with the last
// word when it fits. Break long tokens rather than clipping them out of history.
func wrapTranscript(committed, partial string, width int, cursor string) string {
	type wrapWord struct {
		text string
		dim  bool
	}
	var words []wrapWord
	for _, w := range strings.Fields(terminalText(committed)) {
		words = append(words, wrapWord{text: w})
	}
	for _, w := range strings.Fields(terminalText(partial)) {
		words = append(words, wrapWord{text: w, dim: true})
	}

	var b strings.Builder
	lineLen := 0
	for i, w := range words {
		wordLen := ansi.StringWidth(w.text)
		fitLen := wordLen
		if i == len(words)-1 {
			fitLen += ansi.StringWidth(cursor)
		}
		if lineLen > 0 {
			if lineLen+1+fitLen > width {
				b.WriteByte('\n')
				lineLen = 0
			} else {
				b.WriteByte(' ')
				lineLen++
			}
		}
		if wordLen > width {
			for j, chunk := range strings.Split(ansi.Hardwrap(w.text, width, false), "\n") {
				if j > 0 {
					b.WriteByte('\n')
				}
				chunk = ansi.Truncate(chunk, width, "…")
				writeTranscriptWord(&b, chunk, w.dim)
				lineLen = ansi.StringWidth(chunk)
			}
		} else {
			writeTranscriptWord(&b, w.text, w.dim)
			lineLen += wordLen
		}
	}
	if lineLen+ansi.StringWidth(cursor) <= width {
		b.WriteString(cursor)
	}
	return b.String()
}

func writeTranscriptWord(b *strings.Builder, text string, dim bool) {
	if dim {
		text = transcriptDimStyle.Render(text)
	}
	b.WriteString(text)
}
