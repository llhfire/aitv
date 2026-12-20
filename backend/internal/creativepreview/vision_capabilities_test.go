package creativepreview

import (
	"net/http"
	"testing"
)

func TestVisionCapabilitiesMatchConfiguredStages(t *testing.T) {
	env := newCommerceTestEnv(t)
	f := env.f
	check := func(wantVision, wantBreakdown bool) {
		t.Helper()
		for _, path := range []string{"/api/commerce/capabilities", "/api/creative-tools/capabilities"} {
			rec := f.request(http.MethodGet, path, f.at, f.a.ID, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
			}
			data := decodeCanvasTaskData(t, rec)
			if data["visionConfigured"] != wantVision {
				t.Fatalf("%s vision: %#v", path, data)
			}
			if path == "/api/creative-tools/capabilities" && data["scriptBreakdownConfigured"] != wantBreakdown {
				t.Fatalf("%s breakdown: %#v", path, data)
			}
		}
	}
	check(false, false)
	f.verifyStage("general_text", "text-model", f.upstream.url+"/v1", "text-key")
	check(false, true)
	f.verifyStage("vision", "vision-model", f.upstream.url+"/v1", "vision-key")
	check(true, true)
}
