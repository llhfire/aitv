package commerce

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGenerateProjectPlanMissingProductFacts(t *testing.T) {
	reply, err := json.Marshal(struct {
		Profile ProductBriefProfile `json:"profile"`
		Plan    ScriptPlan          `json:"scriptPlan"`
	}{ProductBriefProfile{ProductName: "收纳架", TargetAudience: []string{"家庭"}, CoreSellingPoints: []string{"节省空间"}, CreatorPersona: "达人"}, sampleScriptPlan()})
	if err != nil {
		t.Fatal(err)
	}
	llm := &fakeCompleter{reply: string(reply)}
	_, _, err = GenerateProjectPlan(context.Background(), llm, GoodsInfo{SKUs: []GoodsSKU{{Name: "标准"}}}, "轻薄粉底液", ProductBriefProfile{})
	if err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{`"salePrice":0`, `"originalPrice":0`, `"sold":0`, `"commentCount":0`, `"price":0`, `"dealPrice":0`} {
		if strings.Contains(llm.user, missing) {
			t.Fatalf("prompt presents missing fact as zero: %s", llm.user)
		}
	}
	if !strings.Contains(llm.user, "未提供的商品信息均为未知") || !strings.Contains(llm.user, "不得臆造价格、销量") {
		t.Fatalf("prompt missing uncertainty instruction: %s", llm.user)
	}
	if !strings.Contains(llm.user, "轻薄粉底液") || strings.Contains(llm.user, "非美妆类目") {
		t.Fatalf("brief missing or misclassified in prompt: %s", llm.user)
	}
}
