package convert

import (
	"context"
	"encoding/binary"
	"fmt"

	"rawconv/internal/cdng"
	"rawconv/internal/media"
	"rawconv/internal/prr"
	"rawconv/internal/timecode"
)

// Player reads any frame of a clip for the preview. It reads ProRes RAW
// itself, not through a media.Source: starting a process for every frame is
// too slow to play a clip. Its methods may run at the same time.
type Player struct {
	clip   rawClip
	frames int
	fps    float64
	tc     *timecode.TC
}

// OpenPlayer opens the clip of p. The Player must be closed.
func (p *Preview) OpenPlayer() (*Player, error) {
	clip, err := openInOrder(p.input)
	if err != nil {
		return nil, err
	}
	probe := p.fw.probe
	return &Player{clip: clip, frames: len(clip.packetSizes()), fps: probe.FPS(), tc: Options{}.startTimecode(probe)}, nil
}

// openInOrder opens all of a clip, with its frames in the order they play: a
// movie may store them in another one.
func openInOrder(input string) (rawClip, error) {
	clip, err := openClip(input, selection{})
	if movie, ok := clip.(*movieClip); ok {
		movie.frames = movie.movie.InOrder()
	}
	return clip, err
}

// Close closes the clip.
func (p *Player) Close() error { return p.clip.Close() }

// Frames is how many frames the clip has, FPS how many play in a second, or
// 0 if that is not known.
func (p *Player) Frames() int  { return p.frames }
func (p *Player) FPS() float64 { return p.fps }

// Timecode is that of frame i, or its number if the clip has none.
func (p *Player) Timecode(i int) string {
	if p.tc == nil {
		return fmt.Sprint(i)
	}
	return p.tc.String(i)
}

// Draft is a small picture of frame i, side by side pixels for every 16 by 16
// sensels (prr.DraftSmall, prr.DraftLarge).
func (p *Player) Draft(ctx context.Context, i, side int) (*prr.Draft, error) {
	if dngs, ok := p.clip.(*dngClip); ok {
		return draftOfDNG(ctx, dngs.Clip, i, side)
	}
	pkt, err := p.clip.packet(ctx, i)
	if err != nil {
		return nil, err
	}
	f, err := prr.ParseFrame(pkt)
	if err != nil {
		return nil, fmt.Errorf("frame %d: %w", i, err)
	}
	return f.Draft(ctx, side)
}

// draftOfDNG takes one CFA quad for every pixel.
func draftOfDNG(ctx context.Context, clip *cdng.Clip, i, side int) (*prr.Draft, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := clip.Frame(i)
	if err != nil {
		return nil, err
	}
	const areaSensels, channels = 16, 3
	d := &prr.Draft{Sensels: areaSensels / side}
	d.Width, d.Height = f.Width/d.Sensels, f.Height/d.Sensels
	d.Pix = make([]uint16, 0, d.Width*d.Height*channels)
	sensel := func(x, y int) uint16 { return binary.LittleEndian.Uint16(f.Data[(y*f.Width+x)*bytesPerSensel:]) }
	for y := range d.Height {
		for x := range d.Width {
			sx, sy := x*d.Sensels, y*d.Sensels
			green := (uint32(sensel(sx+1, sy)) + uint32(sensel(sx, sy+1))) / 2
			d.Pix = append(d.Pix, sensel(sx, sy), uint16(green), sensel(sx+1, sy+1))
		}
	}
	return d, nil
}

// At is p with frame i of its clip to look at.
func (p *Preview) At(ctx context.Context, player *Player, i int) (*Preview, error) {
	if i == p.shown.idx {
		return p, nil
	}
	pkt, err := player.clip.packet(ctx, i)
	if err != nil {
		return nil, err
	}
	f, err := prr.ParseFrame(pkt)
	if err != nil {
		return nil, fmt.Errorf("frame %d: %w", i, err)
	}
	shown := job{idx: i, pkt: pkt, hdr: f.Header}
	if dngs, ok := player.clip.(*dngClip); ok {
		frame, err := dngs.Frame(i)
		if err != nil {
			return nil, err
		}
		shown.buf = frame.Data
	} else if shown.buf, err = f.Decode(ctx); err != nil {
		return nil, fmt.Errorf("frame %d: %w", i, err)
	}
	at := *p
	at.shown = shown
	return &at, nil
}

// Frame is the number of the frame p shows.
func (p *Preview) Frame() int { return p.shown.idx }

// Probe describes the clip.
func (p *Preview) Probe() media.Probe { return p.fw.probe }
