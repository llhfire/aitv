package oneclick

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const replicaMaxTrackFrames = 6

// ID follows the original object. Seen holds one-based source keyframe
// ordinals. Box is relative to the target product photo, never the scene.
// An empty box means that the source face has no corresponding photo evidence.
type ReplicaPart struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Material  string `json:"material"`
	Print     string `json:"print"`
	Recolor   *bool  `json:"recolor,omitempty"` // nil for observations made before color scope was recorded
	Box       []int  `json:"box"`
	Seen      []int  `json:"seen"`
	PrintSeen []int  `json:"printSeen"`
}

const replicaPartInstructions = `
必须返回顶层 parts 数组，按原片实物 id 拆分需要替换的关键部件，全镜最多16条，每件至少一条。同件同部件只写一次。优先区分外盖、侧缘底座、内件、织带和细小印字等易混部位。只列原片实际露出过的部件，不添加画面中没有的东西。seen 是该部件在原片中可见的 frame 序号，递增且无重复，必须与该 id 所在帧一致或为其子集。只露边角也记录，完全遮挡不记录。
recolor 是布尔值。用户明确要求该部件换色或整件换款时填 true，包括随整件换色的侧缘和底座。只改印字、保留原色或未指定时填 false。
printSeen 是该部件实际印刷区域朝向镜头且未完全遮住的帧号，必须为 seen 的递增子集。按原片透视判断该部位能否露出新印刷，只露盖缘、背面、薄侧边时禁止标记正面印刷。无印字、未知或看不到印刷区域时填 []。局部出框时 face 写明仅露何处，出框部件不计入 seen。face 只记姿态，勿夹带原商品颜色。织带记录两端连线方向，occlusion 写明穿指及实物间的压覆关系。
部件的 box 在最后一张新商品图上测量，使用同一千分位格式。color 是该部件颜色，material 仅写可见质感，print 逐字记录印字、字色、位置和排列方向，保留原文与大小写。仅依据新商品图，不能使用原片旧包装或其他部件的颜色和文字。未知字段写“未知”，确认素面写“无印字”。商品图未展示该面时 box 为 []，color、material、print 均写“未知”。name、color、material 各限16字，print 限40字。除品牌原文外均用中文。
只返回紧凑 JSON，不加说明。格式为 {"product":"新包装证据","frames":[{"frame":1,"pose":"当前姿态","visible":1,"items":[{"id":1,"anchor":"人物左手所提礼盒","box":[110,250,460,620],"face":"正面偏右","occlusion":"手指遮住提绳"}]}],"parts":[{"id":1,"name":"盒盖","color":"红色","material":"哑光","print":"中央金字横排某品牌","recolor":true,"box":[100,120,960,650],"seen":[1],"printSeen":[1]}]}。示例只说明格式，按实际图片记录。`

func (p ReplicaPart) valid() bool {
	if p.ID < 1 || !trackEvidence(p.Name, 16) || p.Name == "未知" || strings.Contains(p.Name, "背景") ||
		!trackEvidence(p.Color, 16) || !trackEvidence(p.Material, 16) || p.Print == "" || strings.TrimSpace(p.Print) != p.Print || !trackEvidence("字样"+p.Print, 42) ||
		len(p.Seen) == 0 || len(p.Seen) > replicaMaxTrackFrames {
		return false
	}
	for i, n := range p.Seen {
		if n < 1 || n > replicaMaxTrackFrames || i > 0 && n <= p.Seen[i-1] {
			return false
		}
	}
	for i, n := range p.PrintSeen {
		if !slices.Contains(p.Seen, n) || (i > 0 && n <= p.PrintSeen[i-1]) || len(p.Box) == 0 {
			return false
		}
	}
	if len(p.Box) == 0 {
		return p.Color == "未知" && p.Material == "未知" && p.Print == "未知"
	}
	return len(p.Box) == 4 && (ReplicaTrackItem{Box: [4]int(p.Box)}).ValidBox()
}

// A still review has only the selected original frame. All other reviews
// and persisted tracking validate the entire object-to-frame mapping.
func validateReplicaParts(parts []ReplicaPart, frames []ReplicaTrackFrame, still bool) bool {
	if parts == nil {
		return true // existing evidence predating parts
	}
	if len(parts) == 0 || len(parts) > 16 {
		return false
	}
	visible := map[int]map[int]bool{}
	for _, frame := range frames {
		visible[frame.Frame] = map[int]bool{}
		for _, item := range frame.Items {
			visible[frame.Frame][item.ID] = true
		}
	}
	names := map[int]map[string]bool{}
	for _, part := range parts {
		if !part.valid() || names[part.ID][part.Name] {
			return false
		}
		if names[part.ID] == nil {
			names[part.ID] = map[string]bool{}
		}
		names[part.ID][part.Name] = true
		for _, n := range part.Seen {
			if (!still || visible[n] != nil) && !visible[n][part.ID] {
				return false
			}
		}
	}
	for _, items := range visible {
		for id := range items {
			if len(names[id]) == 0 {
				return false
			}
		}
	}
	return true
}

func (p ReplicaPart) description() string {
	if len(p.Box) == 0 {
		return p.Name + "（商品图未展示，外观未知）"
	}
	if p.Recolor != nil && !*p.Recolor {
		return p.Name + "（保留原底色，印刷：" + p.Print + "）"
	}
	return p.Name + "（" + p.Color + "，" + p.Material + "，印刷：" + p.Print + "）"
}

func (t ReplicaTracking) PartRules() string {
	if len(t.Parts) == 0 || t.Validate(len(t.Frames)) != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("仅在指定替换范围内按实物编号匹配部件。各部件独立保持颜色、质感、印字和字序，禁止互相串色或挪用标志。整组印字和图标固定在部件表面，随部件一起旋转或折弯，禁止为了便于阅读把竖排重排为正立横排。反光部件保留原场景倒影，商品图确证的表面印刷跟随透视，禁止照搬照片里的环境反射。未知处不推断印字，隐藏处不补画。转动、重新露出时也要检查侧边与底缘。")
	for _, p := range t.Parts {
		fmt.Fprintf(&b, "\n#%d %s", p.ID, p.description())
	}
	b.WriteString(t.contactRules(t.Frames))
	return b.String()
}

// The pack shot can show a closed bottle or an uncompressed pouch. Bind
// physical constraints to the observed instance, never to every nearby item.
func (t ReplicaTracking) contactRules(frames []ReplicaTrackFrame) string {
	var bottles, bags []string
	for _, f := range frames {
		for _, it := range f.Items {
			label := fmt.Sprintf("#%d", it.ID)
			bottle := strings.Contains(it.Anchor, "瓶")
			bag := strings.Contains(it.Anchor, "袋")
			lid := false
			for _, p := range t.Parts {
				if !p.visibleAt(f.Frame, it.ID) {
					continue
				}
				bottle = bottle || strings.Contains(p.Name, "瓶")
				bag = bag || strings.Contains(p.Name, "袋")
				lid = lid || strings.Contains(p.Name, "盖")
			}
			if bottle && lid && !slices.Contains(bottles, label) {
				bottles = append(bottles, label)
			}
			if bag && !slices.Contains(bags, label) {
				bags = append(bags, label)
			}
		}
	}
	var b strings.Builder
	if len(bottles) > 0 {
		fmt.Fprintf(&b, "\n%s逐瓶对齐原片同帧的指尖、盖下沿、瓶口、瓶肩与瓶底。保持盖口接触或分离的原间距和瓶颈露出高度，不抬高瓶身填缝，不添加原片未见的螺纹或泵头。", strings.Join(bottles, "、"))
	}
	if len(bags) > 0 {
		fmt.Fprintf(&b, "\n%s逐袋沿原片上下封口、侧边和折角贴合新设计，未指定新形状时保持原有长宽与褶皱，不用商品照比例缩短袋身。逐一核对手指两侧和袋间露出的边角，替换范围内不得留旧包碎片。保留真实空隙和遮挡，不连成一袋。", strings.Join(bags, "、"))
	}
	return b.String()
}

var (
	rimName = regexp.MustCompile("侧缘|侧边|侧壁|盖缘|边沿|边缘|侧面|底缘")
	onlyRim = regexp.MustCompile("(仅|只)(露|见|剩|有|可见)?[^，。]{0,6}(缘|侧边|侧壁|盖边|边角|边沿|边框)|[只仅]露(边|侧|底|背)|盖缘|侧缘朝")
)

func (item ReplicaTrackItem) rimOnly() bool {
	return onlyRim.MatchString(item.Face)
}

// A cropped rim overrides an inconsistent printSeen for the front. An
// actual side marking on a separately identified rim can still be visible.
func (p ReplicaPart) printVisible(frame int, item ReplicaTrackItem) bool {
	if !p.visibleAt(frame, item.ID) || p.PrintSeen != nil && !slices.Contains(p.PrintSeen, frame) {
		return false
	}
	return !item.rimOnly() || p.PrintSeen != nil && rimName.MatchString(p.Name)
}

func (p ReplicaPart) viewRule(frame int, item ReplicaTrackItem) string {
	if p.hasPrint() && !p.printVisible(frame, item) {
		finish := "保留原片可见轮廓"
		if p.Recolor != nil && *p.Recolor && p.Color != "未知" {
			finish = "沿原片可见轮廓原位换成" + p.Color
		}
		return p.Name + finish + "，印字面不可见，禁止转正、补画正面或商标"
	}
	return p.description()
}

func (p ReplicaPart) visibleAt(frame, id int) bool {
	return p.ID == id && slices.Contains(p.Seen, frame)
}

func (p ReplicaPart) isBand() bool {
	return strings.HasSuffix(p.Name, "带") || strings.Contains(p.Name, "织带")
}

// A source pose can mix an old finish into geometry ("金带横绕").
// Only neutralize the noun of an explicitly recolored, visible part.
const sourceTint = `(^|镜头|面部|[，、；上下左右前后面侧缘座脸颊])(?:深|浅|亮|玫瑰|香槟)?[金银白黑红绿青蓝紫黄橙米灰粉]色?`

var (
	tintedBand = regexp.MustCompile(sourceTint + `(?:织带|带)(横|竖|斜|在|朝|绕|字|露|$)`)
	tintedRim  = regexp.MustCompile(sourceTint + `(边缘|边)(一角|朝|露|$)`)
)

func (item ReplicaTrackItem) editFace(parts []ReplicaPart, frame int) string {
	face := item.Face
	for _, p := range parts {
		if !p.visibleAt(frame, item.ID) || p.Recolor == nil || !*p.Recolor || p.Color == "未知" {
			continue
		}
		if p.isBand() {
			face = tintedBand.ReplaceAllString(face, "${1}织带${2}")
		} else if item.rimOnly() && (rimName.MatchString(p.Name) || strings.Contains(p.Name, "底座")) {
			face = tintedRim.ReplaceAllString(face, "$1$2$3")
		}
	}
	return face
}

// Keep the grip and the frame boundary as geometric constraints even in
// the compact prompt. The product photo often shows the complete object.
func (item ReplicaTrackItem) writeContactRules(b *strings.Builder, parts []ReplicaPart, frame int) {
	box := item.Box
	atEdge := box[0] == 0 || box[1] == 0 || box[2] == 1000 || box[3] == 1000
	var hidden []string
	for _, p := range parts {
		if p.ID != item.ID {
			continue
		}
		if !p.visibleAt(frame, item.ID) {
			hidden = append(hidden, p.Name)
			continue
		}
		if p.isBand() {
			b.WriteString("固定带子两端在原片的位置、穿指和压带关系。")
			if p.hasPrint() && p.printVisible(frame, item) {
				b.WriteString("印字与带子整体同角度旋转，单字不得转回正立或改换行列。")
			}
		}
	}
	if item.rimOnly() || strings.Contains(item.Face+item.Occlusion, "出框") || atEdge && len(hidden) > 0 {
		b.WriteString("仅改原片可见轮廓内的商品，保留画面裁切和手指遮挡，禁止移入画内或补全。")
		if len(hidden) > 0 {
			b.WriteString("此刻不画" + strings.Join(hidden, "、") + "。")
		}
	}
}

// Inspect every observed occurrence with the full object. Also require
// one separate verdict per known part at its largest source appearance,
// without multiplying the number of closeups by the number of observations.
func (r ReplicaDetailRequest) partCloseups() []int {
	selected := make([]int, len(r.Parts))
	for j, p := range r.Parts {
		if len(p.Box) != 4 {
			continue
		}
		best := 0
		for _, tr := range r.Tracks {
			for _, it := range tr.Items {
				if !p.visibleAt(tr.Frame, it.ID) || p.hasPrint() && !p.printVisible(tr.Frame, it) {
					continue
				}
				area := (it.Box[2] - it.Box[0]) * (it.Box[3] - it.Box[1])
				if area > best {
					best = area
					selected[j] = tr.Frame
				}
			}
		}
	}
	return selected
}
