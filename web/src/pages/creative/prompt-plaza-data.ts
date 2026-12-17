export const PROMPT_PLAZA_CATEGORIES = ["全部", "口播带货", "短剧剧本", "搞笑小剧场", "参考复刻", "画面运镜"] as const;

export type PromptPlazaCategory = (typeof PROMPT_PLAZA_CATEGORIES)[number];
export type PromptTemplateCategory = Exclude<PromptPlazaCategory, "全部">;

export type PromptTemplate = {
    id: string;
    title: string;
    category: PromptTemplateCategory;
    tags: string[];
    summary: string;
    prompt: string;
    targetRoute: string;
};

export const PROMPT_PLAZA_TEMPLATES: PromptTemplate[] = [
    {
        id: "oral-three-second-hook",
        title: "3 秒痛点钩子口播",
        category: "口播带货",
        tags: ["痛点开场", "强钩子", "带货"],
        summary: "前 3 秒用一句扎心反问留人，随后放大痛点并给出可视化卖点与行动指令。",
        prompt:
            "请为【产品名】写一条 30 秒口播带货脚本，面向【目标人群】：\n1. 前 3 秒用一句直击痛点的反问开场（例如“换季脸干到起皮？”）；\n2. 第 4–10 秒放大真实困扰场景，让用户产生“说的就是我”的代入感；\n3. 第 11–22 秒引出产品，用 3 个可视化卖点证明效果（成分、对比、使用前后）；\n4. 最后 8 秒给出限时优惠与明确行动指令。\n要求：口语化短句，每句不超过 15 字，并标注每段对应的镜头景别与主播表情。",
        targetRoute: "/studio/marketing",
    },
    {
        id: "oral-before-after",
        title: "前后对比测评口播",
        category: "口播带货",
        tags: ["测评", "对比", "信任感"],
        summary: "先展示使用前状态，再用三个维度对比结果，强化真实感与购买信任。",
        prompt:
            "请围绕【产品名】设计一条 45 秒测评对比口播：\n1. 开场直接展示使用前的真实状态，点明“我也怀疑过有没有用”；\n2. 中段按【清洁力/持久度/使用感受】三个维度做前后对比，每个维度给一个具体细节；\n3. 加入一处真实的小缺点或使用注意，提升可信度；\n4. 结尾总结适合人群，并给出购买建议。\n输出格式：画面提示 + 口播台词 + 字幕重点词，镜头以近景和特写为主。",
        targetRoute: "/studio/marketing",
    },
    {
        id: "oral-live-offer",
        title: "直播切片促单口播",
        category: "口播带货",
        tags: ["直播切片", "促单", "限时"],
        summary: "高密度节奏的直播切片话术，突出价格锚点、库存紧张与下单理由。",
        prompt:
            "请为【产品名】写一段 20 秒直播切片促单口播：\n1. 开头用价格锚点制造反差（原价对比到手价）；\n2. 用两句话讲清核心卖点与赠品权益；\n3. 强调本场限量与活动截止时间，营造真实紧迫感，禁止虚假承诺；\n4. 结尾用清晰口令引导点击购物车。\n节奏紧凑，句子短促有停顿感，并标注主播手势与字幕弹出时机。",
        targetRoute: "/studio/marketing",
    },
    {
        id: "drama-office-reversal",
        title: "职场反转爽剧",
        category: "短剧剧本",
        tags: ["职场", "反转", "爽点"],
        summary: "新人被当众为难后亮出底牌，30 秒完成压抑、反转与情绪释放。",
        prompt:
            "请创作一个 30 秒职场反转短剧剧本：\n人物：被轻视的新人【主角】、强势上司【反派】、旁观同事若干。\n结构：\n1. 0–5 秒：主角在会议上被当众否定方案；\n2. 5–15 秒：反派步步紧逼，同事窃窃私语，压抑感拉满；\n3. 15–25 秒：主角亮出关键证据或隐藏身份，局势瞬间反转；\n4. 25–30 秒：反派错愕，主角留下一句金句收尾。\n输出：场景、景别、角色台词、动作神态，并标注每段时长。",
        targetRoute: "/studio/drama",
    },
    {
        id: "drama-suspense-hook",
        title: "15 秒悬疑强钩子",
        category: "短剧剧本",
        tags: ["悬疑", "强钩子", "追更"],
        summary: "用一个反常细节开场，15 秒内抛出悬念并留下追更钩子。",
        prompt:
            "请写一个 15 秒悬疑短剧开场：\n1. 第一镜给一个反常细节（例如手机在无人接听时自己亮起）；\n2. 主角做出一个看似合理却埋下伏笔的选择；\n3. 结尾用一个反转画面或台词抛出核心悬念，让观众想继续看下一集。\n要求：画面感强，少对白多细节，标注每个镜头的景别、运镜与音效提示。",
        targetRoute: "/studio/drama",
    },
    {
        id: "drama-family-emotion",
        title: "家庭情感共鸣",
        category: "短剧剧本",
        tags: ["亲情", "共鸣", "催泪"],
        summary: "围绕一顿饭或一件旧物展开误会与和解，适合中老年向情感短剧。",
        prompt:
            "请创作一个 45 秒家庭情感短剧：\n核心道具：【旧物件或一道家常菜】。\n1. 开场展现母女/父子之间的日常误会与拌嘴；\n2. 中段通过一个细节揭示长辈隐藏的关心；\n3. 结尾用简短对白完成和解，不刻意煽情。\n要求：生活化台词，人物不超过 3 人，标注场景光线、景别与情绪转折点。",
        targetRoute: "/studio/drama",
    },
    {
        id: "skit-pet-reversal",
        title: "宠物反差反转",
        category: "搞笑小剧场",
        tags: ["萌宠", "反差", "反转"],
        summary: "前半段把宠物塑造成拆家小恶魔，后半段用一个道具完成搞笑反转。",
        prompt:
            "请创作一个 15 秒宠物搞笑带货小剧场：\n1. 前 5 秒：宠物把家里弄得一团糟，主人崩溃吐槽；\n2. 中间 5 秒：主人拿出【产品名】，宠物态度立刻一百八十度反转；\n3. 最后 5 秒：用一个夸张定格画面和一句反转台词收尾，自然带出产品卖点。\n要求：节奏快、画面夸张、台词口语化，标注镜头动作与音效点。",
        targetRoute: "/studio/skit",
    },
    {
        id: "skit-office-twist",
        title: "职场神转折",
        category: "搞笑小剧场",
        tags: ["职场", "神转折", "吐槽"],
        summary: "用同事间的日常对话铺垫，最后一句台词完成意想不到的神转折。",
        prompt:
            "请写一个 15 秒职场搞笑小剧场：\n场景：办公室茶水间或工位。\n1. 两名同事围绕【加班/开会/改方案】进行一本正经的对话；\n2. 中间埋下两处误导性铺垫；\n3. 最后一句台词或一个动作完成神转折，并自然引出【产品名】的使用场景。\n要求：对白简短有梗，结尾有记忆点，标注角色表情与镜头切换。",
        targetRoute: "/studio/skit",
    },
    {
        id: "skit-exaggerated-roast",
        title: "夸张吐槽种草",
        category: "搞笑小剧场",
        tags: ["吐槽", "夸张", "种草"],
        summary: "用夸张吐槽的方式吐槽生活痛点，再顺手带出解决方案与产品。",
        prompt:
            "请创作一个 20 秒夸张吐槽种草小剧场：\n1. 主角用夸张表演吐槽【生活痛点】，连续抛出三个让人会心一笑的槽点；\n2. 朋友淡定拿出【产品名】解决问题；\n3. 主角态度瞬间反转，用夸张表情完成种草收尾。\n要求：台词有网感但不低俗，标注每句台词对应的表情、动作与镜头景别。",
        targetRoute: "/studio/skit",
    },
    {
        id: "reference-shot-rhythm",
        title: "爆款镜头节奏复刻",
        category: "参考复刻",
        tags: ["镜头节奏", "爆款结构", "复刻"],
        summary: "拆解参考视频的开场、转折与收尾节奏，替换成新产品或新主题。",
        prompt:
            "请参考我提供的爆款视频，复刻它的镜头节奏与叙事结构，但替换为【新主题/新产品】：\n1. 先列出原视频 0–3 秒、3–10 秒、10–20 秒的关键镜头与情绪变化；\n2. 保持相同的景别切换频率与转场方式，改写为新主题画面；\n3. 保留原视频的钩子结构与结尾行动指令，避免照搬原台词。\n输出：逐镜头脚本，包含时长、景别、画面内容、口播台词与音效提示。",
        targetRoute: "/studio/reference",
    },
    {
        id: "reference-script-structure",
        title: "爆款结构拆解复刻",
        category: "参考复刻",
        tags: ["结构拆解", "脚本改写", "借鉴"],
        summary: "从参考视频提炼钩子、卖点与转化结构，再生成同结构的新脚本。",
        prompt:
            "请分析参考视频的脚本结构：\n1. 提炼开场钩子类型、痛点铺垫方式、卖点呈现顺序与结尾转化话术；\n2. 用同样的结构为【产品名】重写一条新脚本，替换所有具体卖点与场景；\n3. 标注新脚本中每个部分对应的原视频时间段，方便对照拍摄。\n要求：结构一致但表达全新，台词自然口语化。",
        targetRoute: "/studio/reference",
    },
    {
        id: "reference-role-swap",
        title: "人物与商品替换",
        category: "参考复刻",
        tags: ["替换", "同款翻拍", "场景"],
        summary: "保留参考视频的动作与构图，只替换人物形象、场景与商品。",
        prompt:
            "请基于参考视频生成同款翻拍方案：\n1. 保持原视频的机位、人物走位与动作节奏不变；\n2. 将人物替换为【新人物设定】，场景替换为【新场景】，商品替换为【新产品】；\n3. 逐镜头列出画面描述与对应动作，确保商品特写清晰露出；\n4. 给出一句与原视频风格一致的新口播台词。",
        targetRoute: "/studio/reference",
    },
    {
        id: "camera-push-in",
        title: "推近特写运镜",
        category: "画面运镜",
        tags: ["推镜头", "特写", "情绪"],
        summary: "从环境全景缓慢推近到人物眼神或产品细节，强化情绪聚焦。",
        prompt:
            "生成一段【主题】画面：镜头从【环境全景】开始，缓慢平稳地向前推近，最终停留在【人物眼神/产品细节】特写上。\n光线：柔和自然光，背景轻微虚化；\n节奏：前段舒缓，后段逐渐聚焦；\n画面质感：电影感浅景深，色调干净统一，无文字水印。",
        targetRoute: "/canvas",
    },
    {
        id: "camera-orbit-product",
        title: "环绕产品展示",
        category: "画面运镜",
        tags: ["环绕", "产品展示", "商业"],
        summary: "360 度或半环绕运镜展示产品外观与质感，适合电商主图视频。",
        prompt:
            "生成一段【产品名】商业展示画面：镜头围绕产品做 180 度平稳环绕运镜，产品始终位于画面中心。\n背景：简洁纯色或极简桌面场景；\n光线：侧逆光勾勒轮廓，产品表面有柔和质感高光；\n镜头：中近景，匀速移动，画面干净稳定，无多余杂物与文字水印。",
        targetRoute: "/canvas",
    },
    {
        id: "camera-first-person-pov",
        title: "第一人称沉浸视角",
        category: "画面运镜",
        tags: ["POV", "沉浸感", "生活化"],
        summary: "模拟第一人称手持视角，增强代入感与真实生活气息。",
        prompt:
            "生成一段第一人称 POV 画面：以主角视角呈现【日常场景】，镜头带有轻微自然手持晃动，像真实拍摄。\n动作：主角伸手拿起【物品/产品】，镜头随之自然移动并聚焦到物品细节；\n环境：真实生活光线与背景环境音氛围；\n要求：画面自然不刻意，景别以近景和特写为主，无文字水印。",
        targetRoute: "/canvas",
    },
];

/** 按分类与关键词过滤提示词模板；关键词忽略大小写，匹配标题、摘要、标签与正文。 */
export function filterPromptTemplates(
    templates: readonly PromptTemplate[],
    category: PromptPlazaCategory,
    keyword: string,
): PromptTemplate[] {
    const query = keyword.trim().toLowerCase();
    return templates.filter((template) => {
        if (category !== "全部" && template.category !== category) return false;
        if (!query) return true;
        return [template.title, template.summary, template.prompt, ...template.tags].some((field) =>
            field.toLowerCase().includes(query),
        );
    });
}
