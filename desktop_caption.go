package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/joegoldin/audiomemo/internal/config"
	"github.com/joegoldin/audiomemo/internal/desktopmac"
	"github.com/joegoldin/audiomemo/internal/record"
	st "github.com/joegoldin/audiomemo/internal/sessiontypes"
	"github.com/joegoldin/audiomemo/internal/transcribe"
)

func startCaptions(ctx context.Context, c *config.Config, emit func(st.Preview)) (<-chan error, error) {
	if _, err := exec.LookPath(c.Transcribe.Nemo.Binary); err != nil {
		return nil, fmt.Errorf("live captions need local NeMo: %w", err)
	}
	s, err := transcribe.NewLiveStreamer(c, "nemo")
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(ctx)
	pcm, err := record.OpenCaptionSource(life)
	if err != nil {
		cancel()
		return nil, desktopmac.DescribeSystemAudioError(err)
	}
	if err := s.StartCaptions(life, pcm); err != nil {
		cancel()
		pcm.Close()
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		err := captionLoop(life, s, emit)
		cancel()
		s.Stop()
		done <- err
	}()
	return done, nil
}

func captionLoop(ctx context.Context, s *transcribe.Streamer, emit func(st.Preview)) error {
	tick := time.NewTicker(64 * time.Millisecond)
	defer tick.Stop()
	var last st.CaptionLane
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.Done():
			if ctx.Err() != nil {
				return nil
			}
			select {
			case <-s.Err:
				return errors.New("live captions lost the audio source or local NeMo session; check desktop audio and the installed live model")
			default:
				return errors.New("desktop audio stopped; restart live captions to listen again")
			}
		case <-tick.C:
			if p := s.Caption(0); p != last {
				emit(st.Preview{Stable: p.Stable, Tentative: p.Tentative})
				last = p
			}
		}
	}
}
