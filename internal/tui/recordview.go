package tui

import (
	"fmt"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type previewBox struct {
	y, width, height int
	columns          bool
}

func (b previewBox) framed() bool { return b.width >= 12 && b.height >= 3 }

func (b previewBox) contentSize() (width, height int) {
	width, height = b.width, b.height
	if b.framed() {
		width -= 2
		height -= 2
		if b.width >= 22 {
			width -= 2
		}
	} else if height > 1 {
		height--
	}
	if b.columnHeader() {
		height--
	}
	return width, height
}

func (b previewBox) columnHeader() bool { return b.columns && b.height >= 4 }

type recordingLayout struct {
	width            int
	metadata, notice bool
	footer           bool
	box              previewBox
}

func (m *Model) recordingLayout() recordingLayout {
	width, height := m.width, m.height
	if width <= 0 {
		width = 60
	}
	if height <= 0 {
		height = 16
	}
	l := recordingLayout{width: width}
	columns := m.sides != nil && (width >= 100 || width >= 49 && height < 10)
	top, bottom := 1, height
	if height >= 4 {
		l.footer = true
		bottom--
	}
	if bottom-top > 1 && (m.savedMessage != "" || m.streamErr != nil || m.streamWarning != nil || m.streamNote != "") {
		l.notice = true
		top++
	}
	if bottom-top >= 6 {
		l.metadata = true
		top += 2
	}

	l.box = previewBox{y: top, width: width, height: bottom - top, columns: columns}
	return l
}

func (m *Model) resizePreviews() {
	box := m.recordingLayout().box
	if box.height == 0 {
		return
	}
	width, height := box.contentSize()
	if m.sides == nil {
		m.transcript.SetSize(width, height)
	} else {
		m.transcript.setBounds(width, height)
		m.rebuildTimeline(box.columns)
	}
}

func (m *Model) scrollPreview(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.transcript, cmd = m.transcript.Update(msg)
	return m, cmd
}

func (m *Model) handlePreviewMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	box := m.recordingLayout().box
	if msg.Action == tea.MouseActionPress && msg.Y >= box.y && msg.Y < box.y+box.height && msg.X >= 0 && msg.X < box.width {
		if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
			return m.scrollPreview(msg)
		}
	}
	return m, nil
}

func (m *Model) View() string {
	l := m.recordingLayout()
	parts := []string{m.statusLine(l.width)}
	if l.metadata {
		mic := m.opts.DeviceLabel
		if mic == "" {
			mic = m.opts.Device
		}
		out := m.outLabel
		if out == "" {
			out = m.opts.OutputPath
		}
		out = terminalText(out)
		const label = "  out: "
		if available := l.width - len(label); available > 0 && ansi.StringWidth(out) > available {
			out = ansi.TruncateLeft(out, ansi.StringWidth(out)-available+1, "…")
		}
		parts = append(parts, infoStyle.Render(ansi.Truncate("  mic: "+terminalText(mic), l.width, "…")),
			infoStyle.Render(ansi.Truncate(label+out, l.width, "…")))
	}
	if l.notice {
		parts = append(parts, m.noticeLine(l.width))
	}
	if l.box.height > 0 {
		parts = append(parts, m.previewView(l.box))
	}
	if l.footer {
		parts = append(parts, m.keyHints(l.width))
	}
	return strings.Join(parts, "\n")
}

func (m *Model) statusLine(width int) string {
	status := recStyle.Render("● REC")
	switch {
	case m.state == StateSaved:
		status = savedStyle.Render("✓ SAVED")
	case m.state == StateReady:
		status = readyStyle.Render("⏳ READY")
	case m.muted:
		status = muteStyle.Render("🔇 MUTED")
	}
	left := status + "  " + formatDuration(m.elapsed)
	if m.clipsMode {
		left += dimStyle.Render(fmt.Sprintf("  clip %d", m.clipNumber))
	}
	db := vuDBText.Render(formatDB(m.vu.Level()))
	format := dimStyle.Render(fmt.Sprintf("%dkHz %s", m.opts.SampleRate/1000, channelStr(m.opts.Channels)))
	for _, right := range []string{format + "  " + db, db} {
		if gap := width - ansi.StringWidth(left) - ansi.StringWidth(right); gap >= 4 {
			return left + strings.Repeat(" ", gap) + right
		}
	}
	return ansi.Truncate(left, width, "…")
}

func (m *Model) noticeLine(width int) string {
	text, style := m.streamNote, dimStyle
	switch {
	case m.streamErr != nil:
		text, style = fmt.Sprintf("⚠ live transcription stopped: %v", m.streamErr), streamErrStyle
	case m.streamWarning != nil:
		text = m.streamWarning.Error()
	case m.savedMessage != "":
		text, style = "✓ "+m.savedMessage, savedStyle
	}
	return style.Render(ansi.Truncate("  "+terminalText(text), width, "…"))
}

func (m *Model) previewView(box previewBox) string {
	v := &m.transcript
	label, frame := "Transcript", dimStyle
	laneLabel := func(i int) string {
		return sideLabels[i] + " " + renderVUCursor(m.timeline.levels[i], m.muted || m.state != StateRecording)
	}
	if m.sides != nil && !box.columnHeader() {
		label = laneLabel(0) + "  /  " + laneLabel(1)
	}
	if !v.IsAutoScroll() {
		label += "  ·  History"
	} else if !v.viewport.AtTop() {
		label += "  ↑"
	}
	body := v.View()
	if box.columnHeader() {
		body = timelineColumns(laneLabel(0), laneLabel(1), v.width) + "\n" + body
	}
	if !box.framed() {
		if box.height == 1 {
			return body
		}
		return frame.Render(ansi.Truncate(label, box.width, "…")) + "\n" + body
	}

	label = frame.Render(" " + ansi.Truncate(label, box.width-5, "…") + " ")
	rule := func(n int) string { return strings.Repeat("─", n) }
	top := frame.Render("╭─") + label + frame.Render(rule(box.width-3-ansi.StringWidth(label))+"╮")
	padding := ""
	if box.width >= 22 {
		padding = " "
	}
	edge := frame.Render("│")
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		lines[i] = edge + padding + line + padding + edge
	}
	return top + "\n" + strings.Join(lines, "\n") + "\n" + frame.Render("╰"+rule(box.width-2)+"╯")
}

func (m *Model) keyHints(width int) string {
	var hints []string
	switch {
	case m.state == StateReady:
		hints = []string{"[space/m] record", "[q] quit"}
	case m.clipsMode:
		hints = []string{"[q] save clip", "[m] mute"}
	default:
		hints = []string{"[q] stop", "[m] mute"}
	}
	if m.state != StateReady {
		hints = append(hints, "[↑↓] scroll", "[End] live")
	}
	if !m.noBatch {
		hints = append(hints, "[Q] transcribe")
	}
	if width < 60 {
		for i, hint := range hints {
			hints[i] = strings.TrimPrefix(strings.Replace(hint, "]", "", 1), "[")
		}
	}
	var line string
	for _, hint := range hints {
		if ansi.StringWidth(line)+2+ansi.StringWidth(hint) <= width {
			line += "  " + hint
		}
	}
	if line == "" {
		line = ansi.Truncate(hints[0], width, "…")
	}
	return infoStyle.Render(line)
}

func terminalText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))
}
