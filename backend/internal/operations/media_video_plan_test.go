package operations

import (
	"encoding/json"
	"testing"
)

func TestVideoPlan(t *testing.T) {
	for _, raw := range []string{`{}`, `{"action":"review"}`, `{"action":"review","values":{"price":"0"}}`} {
		if out, err := videoPlan(nil, json.RawMessage(raw)); err != nil || out == nil {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{`{"action":"unknown"}`, `{"action":"review","resources":["x"]}`, `{"action":"review","values":{"unknown":"x"}}`} {
		if _, err := videoPlan(nil, json.RawMessage(raw)); err == nil {
			t.Fatal(raw)
		}
	}
}
