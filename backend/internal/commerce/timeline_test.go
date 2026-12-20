package commerce

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestSourceCaptionContract(t *testing.T) {
	data, err := os.ReadFile("../../../fixtures/editing/source-cues.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		CommerceEDL
		Expected []EDLSubtitle
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.RebuildSubtitles()
	if !slices.Equal(fixture.Subtitles, fixture.Expected) {
		t.Fatalf("initial: %+v", fixture.Subtitles)
	}
	fixture.Items[1].ReplaceVisual("image_clip", "cover", 3000)
	fixture.RebuildSubtitles()
	if fixture.Items[1].EndMs != 1500 || !slices.Equal(fixture.Subtitles, fixture.Expected) {
		t.Fatalf("after replacing the visual: %+v", fixture)
	}
	fixture.Items[1].Enabled = false
	fixture.RebuildSubtitles()
	if len(fixture.Subtitles) != 1 || fixture.Subtitles[0].StartMs != 1000 {
		t.Fatalf("after disabling: %+v", fixture.Subtitles)
	}
}

func TestCutPausesAcrossOneSentence(t *testing.T) {
	edl := CommerceEDL{Items: []EDLItem{
		{ID: "opening", Kind: "ai_clip", SourceResourceID: "A", Enabled: true, EndMs: 3000},
		{ID: "take", Kind: "live_clip", SourceResourceID: "A", Enabled: true, EndMs: 6000, Speed: 2, SpokenText: "完整的一句"},
	}}
	edl.Items[1].UseSpokenCaption()
	gaps := []EDLRemovedSegment{{SourceResourceID: "A", StartMs: 2000, EndMs: 3000}, {SourceResourceID: "unused", StartMs: 10, EndMs: 70}}
	edl.CutPauses(gaps)
	edl.CutPauses(gaps)
	if len(edl.Items) != 3 || edl.Items[0].EndMs != 3000 || edl.Items[1].EndMs != 2000 || edl.Items[2].StartMs != 3000 || edl.Items[1].ID == edl.Items[2].ID || len(edl.RemovedSegments) != 1 {
		t.Fatalf("cut twice: %+v", edl)
	}
	if len(edl.Subtitles) != 2 || edl.Subtitles[0].StartMs != 3000 || edl.Subtitles[0].EndMs != 4000 || edl.Subtitles[1].StartMs != 4000 || edl.Subtitles[1].EndMs != 5500 {
		t.Fatalf("captions: %+v", edl.Subtitles)
	}
	edl.CutPauses([]EDLRemovedSegment{{SourceResourceID: "A", EndMs: 6000}})
	if len(edl.Subtitles) != 0 || len(edl.Items) != 1 {
		t.Fatal("stale captions after last take removed")
	}
}

func TestCaptionBindingUsesShotIdentity(t *testing.T) {
	edl := CommerceEDL{Items: []EDLItem{{ShotID: "a", EndMs: 1000, Enabled: true}, {ShotID: "b", EndMs: 1000, Enabled: true}}}
	bindCaptions(edl.Items, []alignmentCue{
		{Cue: EDLSubtitle{Text: "ambiguous", EndMs: 900}},
		{ShotID: "b", Cue: EDLSubtitle{Text: "second", EndMs: 900}},
	})
	edl.RebuildSubtitles()
	if len(edl.Subtitles) != 1 || edl.Subtitles[0].Text != "second" || edl.Subtitles[0].StartMs != 1000 {
		t.Fatalf("unexpected binding: %+v", edl)
	}
}
