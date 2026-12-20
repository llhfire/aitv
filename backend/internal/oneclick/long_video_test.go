package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/protocol"
)

func TestSplitVideoSegmentsDeterministic(t *testing.T) {
	cases := []struct {
		total int
		want  []int
	}{
		{31, []int{11, 10, 10}},
		{46, []int{12, 12, 11, 11}},
		{45, []int{15, 15, 15}},
		{180, []int{15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15}},
		{60, []int{15, 15, 15, 15}},
	}
	for _, tc := range cases {
		got := splitVideoSegments(tc.total)
		if len(got) != len(tc.want) {
			t.Fatalf("total %d segments %v want %v", tc.total, got, tc.want)
		}
		sum := 0
		for i, duration := range got {
			if duration != tc.want[i] {
				t.Fatalf("total %d segments %v want %v", tc.total, got, tc.want)
			}
			if duration < segmentMinSec || duration > segmentMaxSec {
				t.Fatalf("segment %d out of bounds", duration)
			}
			sum += duration
		}
		if sum != tc.total || len(got) > maxLongSegments {
			t.Fatalf("invalid split %v", got)
		}
	}
	if got := splitVideoSegments(0); got != nil {
		t.Fatal("zero duration must not split")
	}
}

type durationAssets struct {
	testAssets
	duration float64
}

func (a durationAssets) ValidateEditWithDuration(context.Context, string, string, []string, []string) (float64, error) {
	return a.duration, nil
}

func newLongBudgetFixture(t *testing.T, credits int64, duration float64) (*BudgetService, *Queue) {
	t.Helper()
	q := fixtureAt(t, filepath.Join(t.TempDir(), "jobs.sqlite"))
	store := creativestudio.NewStore(q.db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := q.db.Create(&creativestudio.Account{ID: "user-a", Username: "test-user", PasswordHash: "fixture", Role: "user", Credits: credits}).Error; err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"video_generate", "video_edit", "general_text", "voice_generate", "lip_sync", "local_compose"} {
		if err := q.db.Create(&creativestudio.StagePrice{Stage: stage, Amount: 10, Version: 1, UpdatedBy: "system"}).Error; err != nil {
			t.Fatal(err)
		}
		if stage != "local_compose" {
			model := &creativestudio.StageModel{Stage: stage, Model: "fixture-model", Endpoint: "https://provider.example", EncryptedKey: "fixture-encrypted", Version: 1, Verified: true, UpdatedBy: "system"}
			if stage == "video_edit" {
				model.VideoProtocol = protocol.Sub2APIVideoProtocol
			}
			if stage == "video_generate" {
				model.VideoProtocol = protocol.Sub2APIVideoProtocol
			}
			if err := q.db.Create(model).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	svc, err := newBudgetService(q, durationAssets{testAssets: testAssets{}, duration: duration})
	if err != nil {
		t.Fatal(err)
	}
	return svc, q
}

func TestEditSegmentTargetOverride(t *testing.T) {
	ctx := context.Background()
	raw := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"只替换产品"}`)

	// Default behavior is unchanged: 29s stays a single edit call.
	svc, _ := newLongBudgetFixture(t, 200, 29)
	quote, lines, err := svc.Quote(ctx, "user-a", "ad-reference", raw)
	if err != nil || quote.Total != 10 || len(lines) != 1 || lines[0].Name != "reference-edit" {
		t.Fatalf("default 29s quote: %v %v %v", quote, lines, err)
	}

	t.Setenv("CREATIVE_EDIT_SEGMENT_SECONDS", "10")
	svc, _ = newLongBudgetFixture(t, 200, 29)
	quote, lines, err = svc.Quote(ctx, "user-a", "ad-reference", raw)
	if err != nil || quote.Total != 40 || len(lines) != 4 {
		t.Fatalf("29s <=10s quote: %v %v %v", quote, lines, err)
	}
	wantNames := []string{"reference-edit-01", "reference-edit-02", "reference-edit-03", "reference-merge"}
	for i, want := range wantNames {
		if lines[i].Name != want {
			t.Fatalf("line %d = %s want %s", i, lines[i].Name, want)
		}
	}
	if got := splitEditVideoSegments(29); fmt.Sprint(got) != fmt.Sprint([]int{10, 10, 9}) {
		t.Fatalf("29s segments = %v", got)
	}
	if got := splitEditVideoSegments(31); fmt.Sprint(got) != fmt.Sprint([]int{8, 8, 8, 7}) {
		t.Fatalf("31s segments with 10s target = %v", got)
	}
	if got := splitEditVideoSegments(180); fmt.Sprint(got) != fmt.Sprint(splitVideoSegments(180)) {
		t.Fatalf("180s should fall back to default split, got %v", got)
	}
	if got := splitEditVideoSegments(8); got != nil {
		t.Fatalf("8s should not split, got %v", got)
	}

	// Quote, worker check and execution must share the same segment plan.
	job, err := svc.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	q := svc.queue
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	composer := &longComposeFake{}
	executor := &Executor{Queue: q, Budget: svc, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 29}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
		t.Fatalf("check quote: %v", err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if fmt.Sprint(composer.lastSplitDurations) != fmt.Sprint([]int{10, 10, 9}) {
		t.Fatalf("split durations = %v", composer.lastSplitDurations)
	}
	if fmt.Sprint(composer.lastEditIDs) != fmt.Sprint([]string{"resource-reference-edit-01", "resource-reference-edit-02", "resource-reference-edit-03"}) {
		t.Fatalf("merged ids = %v", composer.lastEditIDs)
	}
}

func TestLongVideoPlansAndQuotes(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		duration  float64
		kind      string
		input     string
		wantNames []string
		wantTotal int64
	}{
		{
			name: "edit 31s", duration: 31, kind: "ad-reference",
			input:     `{"referenceMode":"edit","referenceVideo":"video","productNote":"修改杯子"}`,
			wantNames: []string{"reference-edit-01", "reference-edit-02", "reference-edit-03", "reference-merge"},
			wantTotal: 40,
		},
		{
			name: "edit 30s single", duration: 30, kind: "ad-reference",
			input:     `{"referenceMode":"edit","referenceVideo":"video","productNote":"修改杯子"}`,
			wantNames: []string{"reference-edit"},
			wantTotal: 10,
		},
		{
			name: "edit 180s with voice", duration: 180, kind: "ad-reference",
			input: `{"referenceMode":"edit","referenceVideo":"video","productNote":"修改杯子","newVoice":true,"voiceText":"这是一段新的口播配音内容"}`,
			wantNames: []string{
				"reference-edit-01", "reference-edit-02", "reference-edit-03", "reference-edit-04", "reference-edit-05", "reference-edit-06",
				"reference-edit-07", "reference-edit-08", "reference-edit-09", "reference-edit-10", "reference-edit-11", "reference-edit-12",
				"reference-merge", "reference-voice", "reference-lipsync",
			},
			wantTotal: 150,
		},
		{
			name: "reference 31s", duration: 0, kind: "ad-reference",
			input:     `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":31,"ratio":"9:16"}`,
			wantNames: []string{"reference-new-01", "reference-new-02", "reference-new-03", "reference-merge"},
			wantTotal: 40,
		},
		{
			name: "reference 30s single", duration: 0, kind: "ad-reference",
			input:     `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":30,"ratio":"9:16"}`,
			wantNames: []string{"reference-new"},
			wantTotal: 10,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newLongBudgetFixture(t, 200, tc.duration)
			quote, lines, err := svc.Quote(ctx, "user-a", tc.kind, json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("quote failed: %v", err)
			}
			if quote.Total != tc.wantTotal || len(lines) != len(tc.wantNames) {
				t.Fatalf("total=%d lines=%d want total=%d names=%v", quote.Total, len(lines), tc.wantTotal, tc.wantNames)
			}
			for i, name := range tc.wantNames {
				if lines[i].Name != name {
					t.Fatalf("line %d = %s want %s", i, lines[i].Name, name)
				}
			}
		})
	}
	svc, _ := newLongBudgetFixture(t, 200, 31)
	for _, raw := range []string{
		`{"referenceMode":"edit","referenceVideo":"video","productNote":"x"}`,
	} {
		if _, _, err := svc.Quote(ctx, "user-a", "ad-reference", json.RawMessage(raw)); err != nil {
			t.Fatal("edit 31s should be accepted", err)
		}
	}
	tooLong := `{"referenceMode":"reference","referenceVideos":["video"],"productNote":"x","duration":181,"ratio":"9:16"}`
	if _, _, err := svc.Quote(ctx, "user-a", "ad-reference", json.RawMessage(tooLong)); err == nil {
		t.Fatal("reference 181s accepted")
	}
	if _, _, err := svc.Quote(ctx, "user-a", "ad-reference", json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"x"}`)); err != nil {
		// 31s is valid; this block only guards against silent regressions.
		t.Fatal(err)
	}
	svcLong, _ := newLongBudgetFixture(t, 200, 181)
	if _, _, err := svcLong.Quote(ctx, "user-a", "ad-reference", json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","productNote":"x"}`)); err == nil {
		t.Fatal("edit 181s accepted")
	}
	rawRef := json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productNote":"x","duration":31,"ratio":"9:16"}`)
	if err := validateSub2APIVideoQuote("ad-reference", rawRef, protocol.Sub2APIVideoProtocol, "reference-new-01", "video_generate"); err != nil {
		t.Fatal("reference segment validation failed", err)
	}
	if err := validateSub2APIVideoQuote("ad-reference", rawRef, protocol.Sub2APIVideoProtocol, "reference-new-99", "video_generate"); err == nil {
		t.Fatal("invalid segment index accepted")
	}
}

type longStored struct {
	data          []byte
	width, height int
	durationMs    int64
}

type longComposeStore struct {
	mu    sync.Mutex
	data  map[string]longStored
	byKey map[string]string
	seq   int
}

func newLongComposeStore() *longComposeStore {
	return &longComposeStore{data: map[string]longStored{}, byKey: map[string]string{}}
}

func (s *longComposeStore) OpenStream(_ context.Context, owner, id string, max int64) (*model.Resource, io.ReadCloser, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.data[id]
	if !ok || owner != "user-a" || int64(len(item.data)) > max {
		return nil, nil, 0, errors.New("not found")
	}
	return &model.Resource{ID: id, UserID: owner, Kind: "video", Status: model.ResourceStatusReady, Size: int64(len(item.data)), Width: item.width, Height: item.height, DurationMs: item.durationMs}, io.NopCloser(bytes.NewReader(item.data)), int64(len(item.data)), nil
}

func (s *longComposeStore) StoreStream(_ context.Context, owner, kind, _, mime string, size int64, width, height int, duration int64, body io.Reader, uploadKey *string) (*model.Resource, bool, error) {
	if owner != "user-a" || kind != "video" || mime != "video/mp4" || uploadKey == nil || *uploadKey == "" {
		return nil, false, errors.New("invalid upload")
	}
	payload, err := io.ReadAll(body)
	if err != nil || int64(len(payload)) != size {
		return nil, false, errors.New("bad size")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existingID, ok := s.byKey[*uploadKey]; ok {
		existing := s.data[existingID]
		if !bytes.Equal(existing.data, payload) || existing.width != width || existing.height != height || existing.durationMs != duration {
			return nil, false, errors.New("upload conflict")
		}
		return &model.Resource{ID: existingID, UserID: owner, Kind: "video", Status: model.ResourceStatusReady, Size: size, Width: width, Height: height, DurationMs: duration}, false, nil
	}
	s.seq++
	id := fmt.Sprintf("res-%d", s.seq)
	s.data[id] = longStored{data: payload, width: width, height: height, durationMs: duration}
	s.byKey[*uploadKey] = id
	return &model.Resource{ID: id, UserID: owner, Kind: "video", Status: model.ResourceStatusReady, Size: size, Width: width, Height: height, DurationMs: duration}, true, nil
}

func TestTOSComposerLongVideoSplitAndEditedMerge(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	temp := t.TempDir()
	if err = os.Chmod(temp, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(temp, "source.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc=size=160x160:rate=10:duration=31",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=31",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "64k", "-shortest", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg encoding unavailable: %v %s", err, out)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["source"] = longStored{data: data, width: 160, height: 160, durationMs: 31000}
	composer, err := NewTOSComposer(store, temp)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := composer.SplitEditSource(ctx, "user-a", "job-long", "source", []int{11, 10, 10})
	if err != nil || len(first) != 3 {
		t.Fatalf("split failed: %v %v", first, err)
	}
	second, err := composer.SplitEditSource(ctx, "user-a", "job-long", "source", []int{11, 10, 10})
	if err != nil || len(second) != 3 {
		t.Fatalf("second split failed: %v", err)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("split not idempotent: %v vs %v", first, second)
		}
		path := filepath.Join(temp, fmt.Sprintf("probe-%d.mp4", i))
		if err = os.WriteFile(path, store.data[first[i]].data, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := composer.probeLong(ctx, path)
		if err != nil || !info.video || !info.audio {
			t.Fatalf("segment probe failed: %+v %v", info, err)
		}
		if math.Abs(info.duration-float64([]int{11, 10, 10}[i])) > 0.75 {
			t.Fatalf("segment duration %.2f", info.duration)
		}
	}
	merged, err := composer.ComposeEdited(ctx, "user-a", "job-long", "source", first)
	if err != nil || merged == "" {
		t.Fatalf("edited merge failed: %v", err)
	}
	mergedAgain, err := composer.ComposeEdited(ctx, "user-a", "job-long", "source", first)
	if err != nil || mergedAgain != merged {
		t.Fatalf("merge not idempotent: %v %v", merged, err)
	}
	path := filepath.Join(temp, "merged.mp4")
	if err = os.WriteFile(path, store.data[merged].data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := composer.probeLong(ctx, path)
	if err != nil || !info.video || !info.audio || math.Abs(info.duration-31) > 0.6 || info.width != 720 || info.height != 720 {
		t.Fatalf("merged probe invalid: %+v %v", info, err)
	}
	generated, err := composer.ComposeGenerated(ctx, "user-a", "job-gen", first[:2], "4:3")
	if err != nil || generated == "" {
		t.Fatalf("generated merge failed: %v", err)
	}
	genInfo, err := composer.probeLong(ctx, filepath.Join(temp, "merged.mp4"))
	if err != nil || !genInfo.video {
		t.Fatal(err)
	}
	genPath := filepath.Join(temp, "generated.mp4")
	if err = os.WriteFile(genPath, store.data[generated].data, 0600); err != nil {
		t.Fatal(err)
	}
	genInfo, err = composer.probeLong(ctx, genPath)
	if err != nil || !genInfo.video || !genInfo.audio || genInfo.width != 960 || genInfo.height != 720 || math.Abs(genInfo.duration-21) > 1 {
		t.Fatalf("generated probe invalid: %+v %v", genInfo, err)
	}
}

func TestTOSComposerSplitsSubThirtySecondEditPlan(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	temp := t.TempDir()
	if err = os.Chmod(temp, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(temp, "source.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc=size=160x160:rate=10:duration=29",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=29",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "64k", "-shortest", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg encoding unavailable: %v %s", err, out)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	store := newLongComposeStore()
	store.data["source"] = longStored{data: data, width: 160, height: 160, durationMs: 29000}
	composer, err := NewTOSComposer(store, temp)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ids, err := composer.SplitEditSource(ctx, "user-a", "job-short", "source", []int{10, 10, 9})
	if err != nil || len(ids) != 3 {
		t.Fatalf("29s split failed: %v %v", ids, err)
	}
	for i, want := range []int{10, 10, 9} {
		path := filepath.Join(temp, fmt.Sprintf("probe-short-%d.mp4", i))
		if err = os.WriteFile(path, store.data[ids[i]].data, 0600); err != nil {
			t.Fatal(err)
		}
		info, probeErr := composer.probeLong(ctx, path)
		if probeErr != nil || !info.video || !info.audio || math.Abs(info.duration-float64(want)) > 0.75 {
			t.Fatalf("segment %d probe invalid: %+v %v", i, info, probeErr)
		}
	}
	merged, err := composer.ComposeEdited(ctx, "user-a", "job-short", "source", ids)
	if err != nil || merged == "" {
		t.Fatalf("29s merge failed: %v %v", merged, err)
	}
	mergedPath := filepath.Join(temp, "merged-short.mp4")
	if err = os.WriteFile(mergedPath, store.data[merged].data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := composer.probeLong(ctx, mergedPath)
	if err != nil || !info.video || !info.audio || math.Abs(info.duration-29) > 0.6 || info.width != 720 || info.height != 720 {
		t.Fatalf("merged 29s probe invalid: %+v %v", info, err)
	}
}

type longComposeFake struct {
	mu                 sync.Mutex
	splitCalls         int
	genCalls           int
	editCalls          int
	lastSplitDurations []int
	splitResult        []string
	mergeResult        string
	lastGenRatio       string
	lastGenIDs         []string
	lastEditIDs        []string
	lastSource         string
}

func (f *longComposeFake) Compose(context.Context, string, string, []string, string) (string, error) {
	return "drama-composed", nil
}

func (f *longComposeFake) SplitEditSource(_ context.Context, _, _, _ string, durations []int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.splitCalls++
	f.lastSplitDurations = append([]int{}, durations...)
	if len(f.splitResult) == len(durations) {
		return append([]string{}, f.splitResult...), nil
	}
	ids := make([]string, len(durations))
	for i := range durations {
		ids[i] = fmt.Sprintf("segment-%d", i+1)
	}
	return ids, nil
}

func (f *longComposeFake) ComposeGenerated(_ context.Context, _, _ string, ids []string, ratio string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.genCalls++
	f.lastGenIDs = append([]string{}, ids...)
	f.lastGenRatio = ratio
	if f.mergeResult != "" {
		return f.mergeResult, nil
	}
	return "merged-generated", nil
}

func (f *longComposeFake) ComposeEdited(_ context.Context, _, _, source string, ids []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.editCalls++
	f.lastEditIDs = append([]string{}, ids...)
	f.lastSource = source
	if f.mergeResult != "" {
		return f.mergeResult, nil
	}
	return "merged-edited", nil
}

func TestExecutorLongReferenceAndPerSegmentResume(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 0)
	input := json.RawMessage(`{"referenceMode":"reference","referenceVideos":["video"],"productNote":"借用运镜","duration":31,"ratio":"9:16"}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || quote.Total != 40 || len(lines) != 4 {
		t.Fatalf("quote: %v %v", quote, lines)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	composer := &longComposeFake{}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: testAssets{}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer}
	worker := &Worker{Executor: executor}
	if err = worker.CheckQuote(ctx, "user-a", quote.ID); err != nil {
		t.Fatal("check quote", err)
	}
	provider.fail, provider.failStep = ErrDefiniteFailure, "reference-new-02"
	if err = executor.RunClaimed(ctx, claimed); !errors.Is(err, ErrDefiniteFailure) {
		t.Fatalf("expected definite failure, got %v", err)
	}
	saved, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || saved.Status != "failed" {
		t.Fatalf("job status %v %s", err, saved.Status)
	}
	// 3 segment lines (30) + merge (10) were reserved; 2 segments committed, failed+merge refunded.
	if got := balance(t, q); got != 80 {
		t.Fatalf("balance after failure = %d want 80", got)
	}
	preview, err := budget.ResumePreview(ctx, "user-a", job.ID)
	if err != nil || !preview.Available || preview.Total != 20 || len(preview.Lines) != 2 {
		t.Fatalf("resume preview %#v %v", preview, err)
	}
	if preview.Lines[0].Name != "reference-new-02" || preview.Lines[1].Name != "reference-merge" {
		t.Fatalf("resume lines %#v", preview.Lines)
	}
	resumed, err := budget.Resume(ctx, "user-a", job.ID, nil)
	if err != nil || resumed.Status != "queued" {
		t.Fatalf("resume %v %v", resumed, err)
	}
	if got := balance(t, q); got != 60 {
		t.Fatalf("balance after resume reserve = %d want 60", got)
	}
	var retryQuote BudgetQuote
	if err = q.db.Where("job_id = ? AND status = ?", job.ID, "reserved").Take(&retryQuote).Error; err != nil {
		t.Fatal(err)
	}
	if retryQuote.Total != 20 {
		t.Fatalf("retry quote total = %d", retryQuote.Total)
	}
	if err = worker.CheckQuote(ctx, "user-a", retryQuote.ID); err != nil {
		t.Fatal("check retry quote", err)
	}
	provider.fail, provider.failStep = nil, ""
	claimed, err = q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim retry", err)
	}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("retry run failed: %v", err)
	}
	if got := balance(t, q); got != 60 {
		t.Fatalf("balance after retry = %d want 60", got)
	}
	counts := map[string]int{}
	provider.mu.Lock()
	for _, call := range provider.calls {
		counts[call.Step]++
	}
	provider.mu.Unlock()
	if counts["reference-new-01"] != 1 || counts["reference-new-02"] != 2 || counts["reference-new-03"] != 1 {
		t.Fatalf("segment call counts %#v", counts)
	}
	if composer.genCalls != 1 || len(composer.lastGenIDs) != 3 || composer.lastGenRatio != "9:16" {
		t.Fatalf("compose generated %d ids=%v ratio=%s", composer.genCalls, composer.lastGenIDs, composer.lastGenRatio)
	}
	final, err := q.Get(ctx, "user-a", job.ID)
	if err != nil || final.Status != "completed" || !bytes.Contains([]byte(final.Output), []byte("merged-generated")) {
		t.Fatalf("final job %v %s", err, final.Output)
	}
	history, err := q.History(ctx, "user-a", job.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundRetry := false
	for _, event := range history {
		if event.Status == "retry_requested" {
			foundRetry = true
		}
	}
	if !foundRetry {
		t.Fatal("retry history missing")
	}
}

func TestExecutorLongEditSplitsSourceAndMerges(t *testing.T) {
	ctx := context.Background()
	budget, q := newLongBudgetFixture(t, 100, 31)
	input := json.RawMessage(`{"referenceMode":"edit","referenceVideo":"video","avatarRef":"avatar","productRefs":["product"],"audioRefs":["audio"],"productNote":"替换产品"}`)
	quote, lines, err := budget.Quote(ctx, "user-a", "ad-reference", input)
	if err != nil || quote.Total != 40 || len(lines) != 4 {
		t.Fatalf("quote: %v %v", quote, lines)
	}
	job, err := budget.Confirm(ctx, "user-a", quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := q.ClaimQuoted(ctx, time.Minute)
	if err != nil || claimed == nil {
		t.Fatal("claim", err)
	}
	provider := &testProvider{}
	composer := &longComposeFake{}
	executor := &Executor{Queue: q, Budget: budget, Models: frozenFixtureModels{}, Assets: durationAssets{testAssets: testAssets{}, duration: 31}, Prices: testPrices{}, Credits: &testCredits{}, Provider: provider, Composer: composer}
	if err = executor.RunClaimed(ctx, claimed); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if composer.splitCalls != 1 || composer.editCalls != 1 || composer.lastSource != "video" {
		t.Fatalf("composer calls split=%d edit=%d source=%s", composer.splitCalls, composer.editCalls, composer.lastSource)
	}
	wantEditIDs := []string{"resource-reference-edit-01", "resource-reference-edit-02", "resource-reference-edit-03"}
	if fmt.Sprint(composer.lastEditIDs) != fmt.Sprint(wantEditIDs) {
		t.Fatalf("edit merge ids %v want edited outputs %v", composer.lastEditIDs, wantEditIDs)
	}
	provider.mu.Lock()
	if len(provider.calls) != 3 {
		t.Fatalf("provider calls %d", len(provider.calls))
	}
	byStep := map[string]StageRequest{}
	for _, call := range provider.calls {
		byStep[call.Step] = call
	}
	for i := 1; i <= 3; i++ {
		wantStep := fmt.Sprintf("reference-edit-%02d", i)
		wantSource := fmt.Sprintf("segment-%d", i)
		call, ok := byStep[wantStep]
		if !ok || call.SourceVideo != wantSource || call.References[0] != wantSource || len(call.References) != 4 {
			t.Fatalf("call %s: %+v", wantStep, call)
		}
		if !bytes.Contains([]byte(call.Prompt), []byte("长视频分段编辑")) {
			t.Fatalf("missing segment note: %s", call.Prompt)
		}
	}
	provider.mu.Unlock()
	if got := balance(t, q); got != 60 {
		t.Fatalf("balance = %d", got)
	}
	final, _ := q.Get(ctx, "user-a", job.ID)
	if final == nil || final.Status != "completed" || !bytes.Contains([]byte(final.Output), []byte("merged-edited")) {
		t.Fatalf("final %+v", final)
	}
}
