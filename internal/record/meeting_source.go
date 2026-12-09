package record

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/joegoldin/audiomemo/internal/meetingcapture"
	"github.com/joegoldin/audiomemo/internal/sessiontypes"
)

// OpenMeetingSource uses one independent FFmpeg input per endpoint. Ordinary
// devices are normalized to 48 kHz stereo PCM, and the native macOS tap keeps
// its rate and channel count (converting float samples to signed 16-bit PCM).
func OpenMeetingSource(ctx context.Context, s sessiontypes.Source) (meetingcapture.Stream, error) {
	return openPCMSource(ctx, s.Device, 48000, 2, true)
}

// OpenCaptionSource captures only desktop playback, directly to a 16 kHz mono pipe.
func OpenCaptionSource(ctx context.Context) (io.ReadCloser, error) {
	device := SystemAudioDevice
	if runtime.GOOS != "darwin" {
		// Resolve the real sink rather than letting Pulse's monitor alias fall
		// back to the default microphone on some PipeWire releases.
		lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		out, err := exec.CommandContext(lookup, "pactl", "get-default-sink").Output()
		if err != nil {
			return nil, fmt.Errorf("find default audio output: %w", err)
		}
		sink := strings.TrimSpace(string(out))
		if sink == "" {
			return nil, errors.New("no default audio output")
		}
		device = sink + ".monitor"
	}
	stream, err := openPCMSource(ctx, device, 16000, 1, false)
	return stream.PCM, err
}

func openPCMSource(ctx context.Context, device string, rate, channels int, nativeTapFormat bool) (meetingcapture.Stream, error) {
	opts := RecordOpts{}
	var tap *systemAudioCapture
	if device == SystemAudioDevice {
		var err error
		tap, err = startSystemAudio()
		if err != nil {
			return meetingcapture.Stream{}, err
		}
		opts.tapSampleRate, opts.tapChannels = tap.sampleRate, tap.channels
		if nativeTapFormat {
			rate, channels = tap.sampleRate, tap.channels
		}
	}
	input := ffmpegInputArgs(device, opts)
	if tap == nil && InputFormat() == "pulse" {
		// The default Pulse fragment can be longer than the alignment budget.
		// Ask for 10 ms at the device format used by the Pulse demuxer.
		input = append([]string{"-fragment_size", "1920"}, input...)
	}
	stream, err := openMeetingFFmpeg(ctx, input, rate, channels, tap)
	if err != nil && tap != nil {
		err = errors.Join(err, tap.close())
	}
	return stream, err
}

func openMeetingFFmpeg(ctx context.Context, input []string, rate, channels int, tap *systemAudioCapture) (meetingcapture.Stream, error) {
	args := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-probesize", "32", "-analyzeduration", "10000"}, input...)
	args = append(args, "-map", "0:a:0", "-ar", fmt.Sprint(rate), "-ac", fmt.Sprint(channels), "-c:a", "pcm_s16le", "-flush_packets", "1", "-f", "s16le", "pipe:1")
	life, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(life, "ffmpeg", args...)
	if tap != nil {
		cmd.ExtraFiles = []*os.File{tap.reader}
	}
	r, w, err := os.Pipe()
	if err != nil {
		cancel()
		return meetingcapture.Stream{}, err
	}
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		cancel()
		w.Close()
		r.Close()
		return meetingcapture.Stream{}, fmt.Errorf("start audio capture FFmpeg: %w", err)
	}
	w.Close()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	var once sync.Once
	var closeErr error
	pcm := &meetingPCM{File: r, close: func() error {
		once.Do(func() {
			cancel()
			closeErr = r.Close()
			if tap != nil {
				closeErr = errors.Join(closeErr, tap.close())
			}
			<-done
		})
		return closeErr
	}}
	return meetingcapture.Stream{PCM: pcm, Rate: rate, Channels: channels}, nil
}

type meetingPCM struct {
	*os.File
	close func() error
}

func (p *meetingPCM) Close() error { return p.close() }
