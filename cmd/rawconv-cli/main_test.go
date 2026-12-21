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
	if err != nil || s.options.Format != convert.FormatCinemaDNG || s.options.Range.Count != 5 || !s.options.Audio || len(s.clips) != 1 {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestTuningFlags(t *testing.T) {
	s, err := parse("-format", "prores-raw", "-psy-rd", "100", "-noise-aware", "100")
	if err != nil || s.options.Texture != 100 || s.options.Noise != 100 {
		t.Errorf("%+v, %v", s.options, err)
	}
	s, err = parse("-compression", "resolve-8:1", "-psy-rd", "100", "-noise-aware", "100")
	if err != nil || s.options.Texture != 100 || s.options.Noise != 100 {
		t.Errorf("%+v, %v", s.options, err)
	}
}

func TestPartFlags(t *testing.T) {
	s, err := parse("-format", "prores-raw", "-profile", "lossless", "-first", "10", "-frames", "5", "-crop", "16:9")
	o := s.options
	if err != nil || !o.Target.IsLossless() || o.Range.First != 10 || o.Range.Count != 5 || o.Crop.String() != "16:9" {
		t.Errorf("%+v, %v", o, err)
	}
}

func TestBadUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-target-ratio", "0.5"},
		{"-psy-rd", "100"}, // 12bit smooths nothing
		{"-noise-aware", "100", "-compression", "lossless"},
		{"-format", "prores-raw", "-compression", "8:1"},
		{"-format", "prores-raw", "-target-ratio", "0.5", "-target-size", "30G"},
		{"-format", "prores-raw", "-target-ratio", "1.5"},
		{"-format", "prores-raw", "-target-size", "30"},
		{"-format", "prores-raw", "-profile", "hq"},
		{"-format", "mp4"},
		{"-exposure", "9"},
		{"-format", "prores-raw", "-profile", "lossless", "-psy-rd", "100"},
		{"-format", "prores-raw", "-psy-rd", "201"},
		{"-first", "-1"},
		{"-crop", "wide"},
	} {
		if _, err := parse(args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
