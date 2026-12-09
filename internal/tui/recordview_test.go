package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/joegoldin/audiomemo/internal/transcribe"
)

func newSplitPreviewModel() *Model {
	m := NewModel(nil, testOpts())
	m.SetSidePreview(&transcribe.SidePreview{Views: [2]*transcribe.Streamer{{}, {}}})
	m.Update(tickMsg(time.Now()))
	return m
}

func TestRecordingViewFitsWindow(t *testing.T) {
	for _, m := range []*Model{NewModel(nil, testOpts()), newSplitPreviewModel(), NewClipsModel(nil, nil, nil, testOpts(), 2, "Saved clip 1!")} {
		m.opts.DeviceLabel = strings.Repeat("入力 🎙️ ", 40)
		m.SetOutLabel("/home/recordings/" + strings.Repeat("subdirectory/", 10) + "meeting.txt (audio held in memory)")
		m.Update(streamWarningMsg{errors.New(strings.Repeat("Connection warning ", 10) + "\nsecond line")})
		m.Update(committedMsg(strings.Repeat("long_identifier", 20)))
		if m.sides != nil {
			m.timeline.update([2]transcribe.SidePreviewUpdate{{}, {
				Committed: []transcribe.TimedPreviewText{timedText(m.startTime, 0, strings.Repeat("👩‍💻你好", 60))},
				Draft:     timedText(m.startTime, 2, "text in progress"),
			}})
		}
		for _, width := range []int{124, 100, 99, 80, 49, 48, 26, 12, 11, 2, 1} {
			for _, height := range []int{24, 12, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1} {
				m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				lines := strings.Split(m.View(), "\n")
				if len(lines) > height {
					t.Fatalf("%dx%d: got %d rows", width, height, len(lines))
				}
				for _, line := range lines {
					if w := ansi.StringWidth(line); w > width {
						t.Fatalf("%dx%d: row is %d columns: %q", width, height, w, line)
					}
				}
			}
		}
	}
}

func TestSplitPreviewLayout(t *testing.T) {
	m := newSplitPreviewModel()
	m.SetOutLabel("/home/recordings/" + strings.Repeat("subdirectory/", 10) + "meeting.txt (audio held in memory)")
	resize := func(width int) string {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 11})
		return ansi.Strip(m.View())
	}
	empty := resize(115)
	if strings.Contains(empty, "Listening") || strings.Contains(empty, "00:01") || !strings.Contains(empty, "…") || !strings.Contains(empty, "meeting.txt") {
		t.Fatalf("unexpected empty preview:\n%s", empty)
	}
	m.timeline.update([2]transcribe.SidePreviewUpdate{
		{Committed: []transcribe.TimedPreviewText{timedText(m.startTime, 1, "Our words")}},
		{Committed: []transcribe.TimedPreviewText{timedText(m.startTime, 2, "Their words")}},
	})
	wide := resize(115)
	header := strings.Split(wide, "\n")[4]
	if ansi.StringWidth(header) != 115 || !strings.Contains(header, "Us") || !strings.Contains(header, "Them") {
		t.Fatalf("column titles should span the frame: %q", header)
	}
	if strings.Count(wide, "00:01") != 1 {
		t.Fatalf("expected one shared marker:\n%s", wide)
	}
	var aligned bool
	for _, row := range strings.Split(wide, "\n") {
		if strings.Contains(row, "Our words") && strings.Contains(row, "Their words") {
			aligned = true
		}
	}
	if !aligned {
		t.Fatalf("wide panes should align both lanes in a shared section:\n%s", wide)
	}
	narrow := resize(40)
	if !strings.Contains(narrow, "Us  Our words") || !strings.Contains(narrow, "Them  Their words") {
		t.Fatalf("narrow pane lost speaker labels:\n%s", narrow)
	}
	t.Logf("wide:\n%s\nnarrow:\n%s", wide, narrow)
}

func TestSplitPreviewScrollsSharedTimeline(t *testing.T) {
	m := newSplitPreviewModel()
	m.timeline.update([2]transcribe.SidePreviewUpdate{
		{Committed: []transcribe.TimedPreviewText{timedText(m.startTime, 1, "Earlier us"), timedText(m.startTime, 12, "Later us")}},
		{Committed: []transcribe.TimedPreviewText{timedText(m.startTime, 2, "Earlier them"), timedText(m.startTime, 13, "Later them")}},
	})
	m.Update(tea.WindowSizeMsg{Width: 105, Height: 7})
	if view := m.View(); !strings.Contains(view, "Later us") || !strings.Contains(view, "Later them") {
		t.Fatalf("both lanes should initially show the latest section:\n%s", view)
	}
	box := m.recordingLayout().box
	m.Update(tea.MouseMsg{X: 90, Y: box.y + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if view := m.View(); m.transcript.IsAutoScroll() || !strings.Contains(view, "Earlier us") || !strings.Contains(view, "Earlier them") {
		t.Fatalf("wheel over the Them side should scroll both lanes:\n%s", view)
	}
	m.timeline.update([2]transcribe.SidePreviewUpdate{{Draft: timedText(m.startTime, 21, "New us")}, {Draft: timedText(m.startTime, 22, "New them")}})
	m.Update(tea.WindowSizeMsg{Width: 45, Height: 7})
	if view := m.View(); m.transcript.IsAutoScroll() || !strings.Contains(view, "Earlier us") || !strings.Contains(view, "Earlier them") {
		t.Fatalf("new text and resize should preserve the browsing section:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if view := m.View(); !m.transcript.IsAutoScroll() || !strings.Contains(view, "New us") || !strings.Contains(view, "New them") {
		t.Fatalf("End should follow the latest section for both lanes:\n%s", view)
	}
}

func timedText(start time.Time, seconds int, text string) transcribe.TimedPreviewText {
	at := start.Add(time.Duration(seconds) * time.Second)
	return transcribe.TimedPreviewText{At: at, Through: at, Text: text}
}

func TestTimelineMarkersAfterGapsAndDuringContinuousSpeech(t *testing.T) {
	var timeline sideTimeline
	start := time.Now()
	timeline.update([2]transcribe.SidePreviewUpdate{
		{Committed: []transcribe.TimedPreviewText{timedText(start, 1, "first"), timedText(start, 3, "same section")}},
		{Committed: []transcribe.TimedPreviewText{timedText(start, 8, "new after silence")}},
	})
	// Text every four seconds should not create silence markers, but should
	// get a new periodic timestamp after 30 seconds.
	for seconds := 12; seconds <= 44; seconds += 4 {
		timeline.update([2]transcribe.SidePreviewUpdate{{Committed: []transcribe.TimedPreviewText{timedText(start, seconds, "more")}}})
	}
	sections := timeline.sections()
	want := []int{1, 8, 40}
	if len(sections) != len(want) {
		t.Fatalf("got %d sections, want %d", len(sections), len(want))
	}
	for i, seconds := range want {
		if got := sections[i].at.Sub(start); got != time.Duration(seconds)*time.Second {
			t.Errorf("marker %d: got %v, want %ds", i, got, seconds)
		}
	}
}
