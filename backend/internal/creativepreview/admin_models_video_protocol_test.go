package creativepreview

import (
	"encoding/json"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/creativestudio"
)

func TestAdminStageVideoProtocolJSONPointer(t *testing.T) {
	encoded, err := json.Marshal(adminStageBindingItem(creativestudio.StageSummary{Stage: "video_generate"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"videoProtocol":null`) {
		t.Fatalf("undeclared video protocol did not encode as null: %s", encoded)
	}
	encoded, err = json.Marshal(adminStageBindingItem(creativestudio.StageSummary{Stage: "video_generate", VideoProtocol: "sub2api"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"videoProtocol":"sub2api"`) {
		t.Fatalf("declared video protocol missing: %s", encoded)
	}

	var omitted adminStageBindRequest
	if err := json.Unmarshal([]byte(`{"stage":"video_generate"}`), &omitted); err != nil || omitted.VideoProtocol != nil {
		t.Fatalf("omitted protocol = %#v, %v", omitted.VideoProtocol, err)
	}
	var cleared adminStageBindRequest
	if err := json.Unmarshal([]byte(`{"stage":"video_generate","videoProtocol":""}`), &cleared); err != nil || cleared.VideoProtocol == nil || *cleared.VideoProtocol != "" {
		t.Fatalf("explicit clear protocol = %#v, %v", cleared.VideoProtocol, err)
	}
	var declared adminStageBindRequest
	if err := json.Unmarshal([]byte(`{"stage":"video_generate","videoProtocol":"sub2api"}`), &declared); err != nil || declared.VideoProtocol == nil || *declared.VideoProtocol != "sub2api" {
		t.Fatalf("declared protocol = %#v, %v", declared.VideoProtocol, err)
	}
}
