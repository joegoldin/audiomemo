package transcribe

import (
	"bufio"
	"bytes"
	"io"
	"testing"
)

func TestSidePreviewDemultiplexesWithoutRetainingLiveOnlyAudio(t *testing.T) {
	stereo := []byte{1, 2, 11, 12, 3, 4, 13, 14}
	for _, keep := range []bool{false, true} {
		var us, them, retained bytes.Buffer
		var save io.Writer
		if keep {
			save = &retained
		}
		if err := feedSides(bytes.NewReader(stereo), [2]io.Writer{&us, &them}, save); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(us.Bytes(), []byte{1, 2, 3, 4}) || !bytes.Equal(them.Bytes(), []byte{11, 12, 13, 14}) {
			t.Fatalf("crossed channels: Us=%v Them=%v", us.Bytes(), them.Bytes())
		}
		if keep && !bytes.Equal(stereo, retained.Bytes()) || !keep && retained.Len() != 0 {
			t.Fatalf("keep=%v retained=%v", keep, retained.Bytes())
		}
	}
}

func TestSideTimelinePreservesDraftTimeAndOnlyReturnsNewCommits(t *testing.T) {
	us, them := NewStreamer("", false), NewStreamer("", false)
	var saved bytes.Buffer
	us.trackPreview = true
	us.writer = bufio.NewWriter(&saved)
	p := SidePreview{Views: [2]*Streamer{us, them}}

	us.partial("one")
	first := p.Timeline([2]int{})[0].Draft
	us.partial("one two")
	draft := p.Timeline([2]int{})[0].Draft
	if first.At.IsZero() || draft.At != first.At || draft.Text != "one two" || draft.Through.Before(first.Through) {
		t.Fatalf("revising a draft should preserve its start: first=%+v revised=%+v", first, draft)
	}
	if err := us.commit("one two."); err != nil {
		t.Fatal(err)
	}
	if err := us.commit("three."); err != nil {
		t.Fatal(err)
	}
	updates := p.Timeline([2]int{})
	if len(updates[0].Committed) != 2 || !updates[0].Draft.At.IsZero() || len(updates[1].Committed) != 0 {
		t.Fatalf("unexpected timeline update: %+v", updates)
	}
	if got := updates[0].Committed[0]; got.At != first.At || got.Through != draft.Through || got.Text != "one two." {
		t.Fatalf("commit should retain its draft timing: %+v", got)
	}
	next := p.Timeline([2]int{1, 0})[0].Committed
	if len(next) != 1 || next[0].Text != "three." || next[0].At.Before(draft.Through) {
		t.Fatalf("expected only the next commit with a receipt time: %+v", next)
	}
	if saved.String() != "one two.\nthree.\n" {
		t.Fatalf("preview timing must not change saved text: %q", &saved)
	}
}
