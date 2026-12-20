package mediakit

import (
	"encoding/json"
	"testing"
)

func TestRejectInvalidVideoParameters(t *testing.T) {
	for _, raw := range []string{
		`{"action":"review","resources":["x"],"values":{"price":"NaN"}}`,
		`{"action":"review","resources":["x"],"values":{"gift":"1.5"}}`,
		`{"action":"review","resources":["https://not-accepted.invalid"]}`,
		`{"action":"review","resources":["x"],"values":{"avoid":"token=123"}}`,
		`{"action":"review","resources":["x"],"owner":"x"}`,
		`{"action":"add-video-invisible-watermark","resources":["x"],"values":{"watermark_content":"9223372036854775808"}}`,
		`{"action":"video-ocr","resources":["x"],"values":{"mode":"unknown"}}`,
		`{"action":"video-ocr","resources":["x"],"values":{"video_url":"x"}}`,
		`{"action":"drama-recap","resources":["x"],"scriptJob":"x"}`,
		`{"action":"segment-scenes","resources":["x"],"values":{"min_duration":"40","max_duration":"10"}}`,
		`{"action":"erase-video-subtitle-pro","resources":["x"],"values":{"boxes":"0.1,0.1,1.1,0.7"}}`,
		`{"action":"erase-video-subtitle-pro","resources":["x"],"values":{"times":"10,5"}}`,
		`{"action":"extract-frames","resources":["x"],"values":{"snapshot_type":"SpecifiedFrames","points":"2"}}`,
	} {
		if _, _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("unexpected acceptance %s", raw)
		}
	}
}

func TestVideoParameterMapping(t *testing.T) {
	for _, example := range []struct{ raw, field, want string }{
		{`{"action":"drama-recap","scriptJob":"x"}`, "drama_recap_config", `{"auto_generate_recap":true,"pause_time":120}`},
		{`{"action":"drama-recap","scriptJob":"x","values":{"recap_text":"开场","drama_recap_config.pause_time":"300"}}`, "drama_recap_config", `{"auto_generate_recap":false,"pause_time":300}`},
		{`{"action":"extract-frames","resources":["x"],"values":{"snapshot_type":"SpecifiedTime","points":"0，2.5"}}`, "specified_time", `[0,2.5]`},
		{`{"action":"erase-video-subtitle-pro","resources":["x"],"values":{"times":"0,5"}}`, "time_segment_filter", `{"mode":"selected","segments":[{"end_time":5,"start_time":0}]}`},
	} {
		in, tool, err := Parse([]byte(example.raw))
		if err != nil {
			t.Fatal(err)
		}
		p, err := in.Params(tool, tool.Steps[0])
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(p[example.field])
		if string(raw) != example.want {
			t.Errorf("%s=%s", example.field, raw)
		}
	}
}
