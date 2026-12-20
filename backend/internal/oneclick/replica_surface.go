package oneclick

import (
	"fmt"
	"regexp"
	"strings"
)

// Older observations did not record edit scope. Infer a whole-object color
// change only from an explicit request, never from the generated copy or the
// color of the product photo.
var replicaColorChange = regexp.MustCompile(`(?:换|改)[^，。；、\n]{0,20}[为成][^，。；、\n]{0,8}色`)
var replicaColorProtected = regexp.MustCompile(`(?:不|勿|禁止|保留|保持|严禁)[^，。；、\n]{0,12}色|(?:只|仅)[^，。；、\n]{0,6}(?:印刷|商标|印字|文字|图案)`)
var replicaWholeColor = regexp.MustCompile(`(?:换[^，。；、\n]{0,20}(?:盒|瓶|罐|袋|包装|商品)|(?:盒|瓶|罐|袋|包装|商品|整件|整体)(?:统一)?[换改])(?:为|成)([\p{Han}]{1,3}?色)`)
var replicaMixedColor = regexp.MustCompile(`双色|多色|拼色|渐变|撞色|配色|镶边|[配拼带嵌加搭][金银黑白红黄蓝绿紫灰橙粉青]|[金银黑白红黄蓝绿紫灰橙粉青][圈边底]`)

func (p ReplicaPart) changeSurfaceColor(request string) bool {
	if p.Recolor != nil {
		return *p.Recolor
	}
	return replicaColorChange.MatchString(request) && !replicaColorProtected.MatchString(request)
}

// The photo can establish the face color without showing the base. Only
// extend the user's explicit single-color replacement to an unseen rim if
// the whole shot has one item and the observed finishes agree. Do not
// infer a material, a print or the appearance of an unrelated component.
func (t ReplicaTracking) requestedRimColor(request string) string {
	match := replicaWholeColor.FindStringSubmatchIndex(request)
	if match == nil || replicaColorProtected.MatchString(request) || replicaMixedColor.MatchString(request) ||
		strings.Contains(request[match[1]:], "色") {
		return ""
	}
	color := request[match[2]:match[3]]
	confirmed := false
	for _, p := range t.Parts {
		if p.ID != 1 || p.Recolor == nil || !*p.Recolor {
			return ""
		}
		if p.Color == "未知" {
			continue
		}
		if p.Color != color && strings.TrimLeft(p.Color, "深浅亮纯") != color {
			return ""
		}
		confirmed = true
	}
	if !confirmed {
		return ""
	}
	return color
}

// When every item has a hidden printed face, use only the source pose and
// visible material evidence. A visible mark on even one other item needs
// the normal design reference. Missing tracks are not proof of invisibility.
func (t ReplicaTracking) hiddenSurfaceRules(pos int, request string) string {
	f := t.Frames[pos]
	rimColor := t.requestedRimColor(request)
	var surfaces strings.Builder
	for _, item := range f.Items {
		hidden, described := false, false
		for _, p := range t.Parts {
			if p.ID != item.ID {
				continue
			}
			visible := p.visibleAt(f.Frame, item.ID)
			if p.hasPrint() {
				if p.printVisible(f.Frame, item) {
					return ""
				}
				if visible || p.PrintSeen != nil {
					hidden = true
				}
			}
			if !visible {
				continue
			}
			described = true
			fmt.Fprintf(&surfaces, "\n#%d %s", item.ID, p.Name)
			if len(p.Box) == 4 && p.changeSurfaceColor(request) && p.Color != "未知" {
				fmt.Fprintf(&surfaces, "仅将原有可见区域改成%s", p.Color)
				if p.Material != "未知" {
					surfaces.WriteString("，" + p.Material)
				}
				surfaces.WriteString("，连同同一部件边缘和接缝一起换色，保留原有反光。")
			} else if rimColor != "" && p.Color == "未知" && (rimName.MatchString(p.Name) || p.Name == "底座") {
				fmt.Fprintf(&surfaces, "仅将原有可见区域改成%s，边缘与接缝同步换色，保留原有材质、反光和遮挡，不补画隐藏面。", rimColor)
			} else {
				surfaces.WriteString("保持原有颜色与材质。")
			}
		}
		if !hidden || !described {
			return ""
		}
	}
	if surfaces.Len() == 0 {
		return ""
	}
	return "原片决定使用状态。此刻印字区域不可见，所有露出部分按下列要求原位处理，不加字或图案。禁止左右镜像、转动或增厚商品。严格沿用原轮廓的宽高、边界、倾斜透视和手指覆盖位置，保留运动模糊。" + surfaces.String() + t.contactRules(t.Frames[pos:pos+1])
}
