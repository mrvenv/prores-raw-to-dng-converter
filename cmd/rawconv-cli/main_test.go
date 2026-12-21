package main

import (
	"flag"
	"io"
	"testing"

	"rawconv/internal/convert"
)

func parse(args ...string) (settings, error) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return parseFlags(fs, append(args, "clip.mov"))
}

func TestTargetFlags(t *testing.T) {
	for _, c := range []struct {
		want string
		args []string
	}{
		{"50%", nil},
		{"30%", []string{"--target-ratio", "0.3"}},
		{"30GB", []string{"-target-size", "30G"}},
		{"standard", []string{"-profile", "standard"}},
	} {
		s, err := parse(append([]string{"-format", "prores-raw"}, c.args...)...)
		if err != nil || s.options.Format != convert.FormatProResRAW || s.options.Target.String() != c.want {
			t.Errorf("%v: %v, %v", c.args, s.options.Target, err)
		}
	}
}

func TestDefaultFormatIsDNG(t *testing.T) {
	s, err := parse("-frames", "5")
	if err != nil || s.options.Format != convert.FormatCinemaDNG || s.options.MaxFrames != 5 || !s.options.Audio || len(s.clips) != 1 {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestTuningFlags(t *testing.T) {
	s, err := parse("-format", "prores-raw", "-psy-rd", "-noise-aware")
	if err != nil || !s.options.KeepTexture || !s.options.NoiseAware {
		t.Errorf("%+v, %v", s.options, err)
	}
	s, err = parse("-compression", "resolve-8:1", "-psy-rd", "-noise-aware")
	if err != nil || !s.options.KeepTexture || !s.options.NoiseAware {
		t.Errorf("%+v, %v", s.options, err)
	}
}

func TestBadUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-target-ratio", "0.5"},
		{"-psy-rd"}, // 12bit smooths nothing
		{"-noise-aware", "-compression", "lossless"},
		{"-format", "prores-raw", "-compression", "8:1"},
		{"-format", "prores-raw", "-frames", "5"},
		{"-format", "prores-raw", "-target-ratio", "0.5", "-target-size", "30G"},
		{"-format", "prores-raw", "-target-ratio", "1.5"},
		{"-format", "prores-raw", "-target-size", "30"},
		{"-format", "prores-raw", "-profile", "hq"},
		{"-format", "mp4"},
		{"-exposure", "9"},
	} {
		if _, err := parse(args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
