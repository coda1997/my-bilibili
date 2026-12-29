package playertest

import (
	"context"
	"slices"
	"time"

	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

type Call struct {
	Name    string
	Value   float64
	Part    catalog.PartID
	Quality app.QualityID
	Line    app.LineID
}
type Player struct {
	Current app.State
	Calls   []Call
	Ticks   int
	Err     error
}

func (p *Player) State() app.State {
	s := p.Current
	s.Video.Parts = slices.Clone(s.Video.Parts)
	if s.Video.Live != nil {
		live := *s.Video.Live
		s.Video.Live = &live
	}
	s.Qualities = slices.Clone(s.Qualities)
	s.Lines = slices.Clone(s.Lines)
	return s
}
func (p *Player) record(name string) error {
	p.Calls = append(p.Calls, Call{Name: name})
	return p.Err
}
func (p *Player) Start(context.Context) error { return p.record("start") }
func (p *Player) RetryDetail() error          { return p.record("retry-detail") }
func (p *Player) SelectQuality(id app.QualityID) error {
	p.Calls = append(p.Calls, Call{Name: "quality", Quality: id})
	return p.Err
}
func (p *Player) SelectLine(id app.LineID) error {
	p.Calls = append(p.Calls, Call{Name: "line", Line: id})
	return p.Err
}
func (p *Player) RefreshLive() error { return p.record("refresh-live") }
func (p *Player) SelectPart(id catalog.PartID) error {
	p.Calls = append(p.Calls, Call{Name: "part", Part: id})
	return p.Err
}
func (p *Player) NextPart() error       { return p.record("next") }
func (p *Player) RetrySelection() error { return p.record("retry-selection") }
func (p *Player) RetryPlayback() error  { return p.record("retry-playback") }
func (p *Player) Play() error           { return p.record("play") }
func (p *Player) Pause() error          { return p.record("pause") }
func (p *Player) Toggle() error         { return p.record("toggle") }
func (p *Player) Seek(d time.Duration) error {
	p.Calls = append(p.Calls, Call{Name: "seek", Value: d.Seconds()})
	return p.Err
}
func (p *Player) SetVolume(x float64) error {
	p.Calls = append(p.Calls, Call{Name: "volume", Value: x})
	return p.Err
}
func (p *Player) SetRate(x float64) error {
	p.Calls = append(p.Calls, Call{Name: "rate", Value: x})
	return p.Err
}
func (p *Player) SetModes(modes app.PlaybackModes) error {
	p.Current.Modes = modes
	return p.record("modes")
}
func (p *Player) ToggleMute() error { return p.record("mute") }
func (p *Player) Tick()             { p.Ticks++ }
func (p *Player) Close() error      { return p.record("close") }

func New() *Player {
	return &Player{Current: app.State{
		DetailPhase:  app.DetailReady,
		Video:        catalog.Video{ID: "preview-video", Title: "Fixture preview", Creator: "Preview creator", Description: "Original local fixture description", CoverID: "preview-cover", Parts: []catalog.Part{{ID: "part-1", Title: "First", Duration: 10 * time.Second}, {ID: "part-2", Title: "Second", Duration: 10 * time.Second}}},
		SelectedPart: "part-1", PlaybackPart: "part-1", Volume: .2, Rate: 1,
		Playback: playback.Snapshot{State: playback.Paused, Generation: 1, Duration: 10 * time.Second, Position: time.Second},
	}}
}

func (p *Player) SetRealContent() {
	p.Current.Video.Title, p.Current.Video.Creator, p.Current.Video.Description = "测试视频", "测试作者", "测试简介"
	p.Current.Video.Parts[0].Title, p.Current.Video.Parts[1].Title = "第一集", "第二集"
	p.Current.Qualities = []app.Quality{
		{ID: "returned-low-exact", Label: "画质一", Width: 1920, Height: 1080},
		{ID: "returned-high-exact", Label: "画质二", Width: 1280, Height: 720},
	}
	p.Current.SelectedQuality, p.Current.PlaybackQuality = "returned-low-exact", "returned-low-exact"
}
