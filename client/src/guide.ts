// 新手指南：登录公告速览 + 游戏内指南窗口（画面左上「新手指南」钮）+ 第一次进游戏的提示横额。
// 内容是简体源文字，显示时经 Ui.text 的 i18n 转换（繁体模式自动转繁，简体原样），与全站做法一致。
// 纯客户端、只读说明：不送任何指令给服务端，不影响战斗与移动；窗口随时可关，提示横额不挡操作。
// 事实来源：docs/手册.md（练级/捕捉/骑乘/组队/转生章节）；限时活动只写「以公告为准」，
// 不预设任何活动倍率或时段（活动框架与排程由服务端 config 决定）。

import { FONT, InputBox, measure, type Ui } from "./ui.ts";
import { display } from "./i18n.ts";
import { shortcutLayout, type ShortcutRect } from "./shortcuts.ts";
import { VIEW_W, viewOx } from "./viewport.ts";
import { TELEPORT_PAGE, clampDestPage, destPages, destRecommended, filterDests } from "./teleport.ts";
import { CERTIFICATE_LINES, PETGUIDE_PAGE, filterPetGuide, petGuideLines } from "./petguide.ts";

export interface GuideSection { id: string; title: string; lines: string[]; }

/** 練級推薦地點（與服務端 levelspot.go 同表；傳送由服務端驗證座標/冷卻/狀態） */
export interface LevelSpot { min: number; max: number; name: string; enemy: string; note: string; }
export const LEVEL_SPOTS: LevelSpot[] = [
  { min: 1, max: 7, name: "萨伊那斯", enemy: "1-3", note: "村外草原先熟悉戰鬥，召喚陪練、著齊新手裝再打。" },
  { min: 8, max: 14, name: "森林洞窟１楼", enemy: "10-13", note: "每場最多3隻，陪練助戰下穩陣升級。" },
  { min: 15, max: 21, name: "卡鲁它那的洞窟２楼", enemy: "15-22", note: "敵人同你差唔多級，記得帶回復道具。" },
  { min: 22, max: 28, name: "盗贼的洞窟地下１楼", enemy: "25-28", note: "逐段推進，血回滿先再遇敵。" },
  { min: 29, max: 38, name: "吉鲁的海底通路", enemy: "35-38", note: "怪物密集，帶回復道具與陪練。" },
  { min: 39, max: 47, name: "没落的矿坑１楼", enemy: "40-42", note: "每場敵人少，適合穩陣衝級。" },
  { min: 48, max: 59, name: "五兄弟的山寨地下3楼", enemy: "52-56", note: "山寨練功升級穩定，陪練更安全。" },
  { min: 60, max: 79, name: "阿斯玛鲁矿山6楼", enemy: "60-63", note: "礦山深處經驗好，注意補血設定。" },
  { min: 80, max: 99, name: "漆黑的洞窟 地下1楼", enemy: "87", note: "往深層敵人更強，量力而行。" },
  { min: 100, max: 120, name: "斯洛克洞窟第六层", enemy: "101-110", note: "衝120級準備轉生前置。" },
];

/** 按等級推薦地點編號（0 起；超過 120 用最後一個） */
export function recommendedSpot(level: number): number {
  const i = LEVEL_SPOTS.findIndex((s) => level <= s.max);
  return i < 0 ? LEVEL_SPOTS.length - 1 : i;
}

/** 游戏内指南的章节（顺序即左栏选单顺序） */
export const GUIDE_SECTIONS: GuideSection[] = [
  {
    id: "leveling", title: "练级路线",
    lines: [
      "出生村（萨姆吉尔、玛丽娜丝、加加、卡鲁它那）先做三件事：找长老登记记录点、认护士的位置、到道具店买合等级的装备与回复道具。",
      "按画面上方的「任务查询」，「可接任务」页列出现在就能接的委托，滑鼠停上去会写找哪个 NPC、在哪一层；打勾的任务显示在画面右上角。",
      "练级先在村子周边遇敌，等级与装备跟上了再慢慢走远；打不过就逃跑，或用系统窗口的「回记录点」回去找护士回复。",
      "每升一级有 3 点可分配点数，在状态窗口（Ctrl+S）里加到体力、腕力、耐力、敏捷；点数不加等于白升。",
      "加错点可以去萨姆吉尔村找「重置点数师」重置人物点数，全部退回重新分配；1-50级免费，51级起每次10000石币。传送列表已移除新手村，去萨姆吉尔村即可。",
      "想省操作：画面左上有一按开关的「自动遇敌／自动战斗」，战斗画面左上也有「自动战斗 开／关」，打到一半可随时开或取消（下一回合生效）；快速战斗在系统窗口 → 战斗设定，补血时机与补气时机可分开设定百分比（补气设0％只在MP不够放补血精灵时喝气力药）；手动移动、换地图或耐久力太低时自动遇敌会自己停。",
      "经验共享是预设开着的：战斗结束时还在场的人物、出战宠物与骑宠都拿到经验（按三者最低等级折算，不是平分）。",
    ],
  },
  {
    id: "teleport", title: "传送列表",
    lines: [
      "一按传送去各大城镇与洞穴入口（洞穴只到最上层，不会跳过深层探索）。",
      "也可以打 /tp list 看列表、/tp 编号 传送；冷却30秒，队长传送全队与陪练跟随。",
      "战斗、交易、摆摊、竞技场排队中不能传送；队员要请队长传送。",
    ],
  },
  {
    id: "pets", title: "宠物捕捉与交换",
    lines: [
      "捕捉：战斗中按「捕捉」再选一个敌人。敌人 HP 越少越好抓；比自己高 5 级以上、宠物栏满了、或需要道具的敌人抓不到。道具「捕获之果」也能帮忙。",
      "捉宠小提示：捉宠前先把敌人打到残血、让它睡着再捉，成功率会高很多；满血直接捉很难成功，稀有宠更要先催眠。",
      "抓到的宠物忠诚度最多 60；忠诚太低会不听话（乱打、乱用技能、逃走），靠一起战斗与升级慢慢养回来。",
      "宠物窗口（Ctrl+P）：宠物栏 5 格，状态钮轮换休息 → 待命（最多 4 只）→ 出战（1 只）；战斗中按「换宠物」叫出待命的，新宠物下一回合才行动。",
      "出战宠物打完一场、逃走或被击飞后仍保留出战设定，下一场自动入场，不用每场重新换；想换另一只才到宠物窗口改。",
      "宠物店可以买宠物、寄放（50 + 等级×4 石币）与领回；寄放固定 30 格（不跟转生次数），寄放的宠物不占宠物栏。",
      "宠物技能店有卖「手下留情」（3000 石币）：打到对方剩 1 血不会打死，捉宠时很好用。",
      "新手洞4隻新暴龍已大幅降低出現率同捕獲率，指定一隻約0.25%一場，係稀有寵；已捉到嘅不變。",
      "萨姆吉尔村有全收购商人：什么都收，收购价是原价两成，清杂物不用逐间店跑；陪练公仔与特殊物品不收。",
      "跟玩家交换宠物：面向对方按「交易」钮，窗口里选宠物放上去，两边都锁定并按确定才完成交换；也可以摆摊标价卖宠物。",
      "改名只有捕获这只宠物的人能改；丢出就是放生，丢在地上的宠物只有丢的人能捡回，30 秒后消失。",
    ],
  },
  {
    id: "riding", title: "骑乘",
    lines: [
      "能骑的宠物忠诚度到 100 时，宠物窗口会出现「骑乘」钮；骑着时再按一次就下来。",
      "条件：骑乘训练师的课程等级要够（四个家族村庄都有训练师）、宠物最多比人高 10 级、转生过的宠物不能骑。",
      "证书骑宠要先用对应的骑乘书学会；四色老虎按人物颜色；庄园骑宠（蓝暴、红暴）按家族守护精灵分，唔系按村分：光明精灵左迪洛斯（蓝暴）、黑暗精灵巴朵兰恩（红暴），要入庄园找秘书拎书，先要是占领该庄园的家族成员，或用庄园邀请函／通行证入场；无家族又无函证入唔到庄园。拎到骑乘书后，学书本身唔使家族，用掉学会就能骑；旧证明石同样跟自己家族的守护精灵学，加入家族后直接用掉即可。秘书派书之前派錯色已修正（光明蓝暴书、黑暗红暴书），之前派錯的书已自动换返啱色。",
      "新手包送常用骑乘书：拉奇鲁哥、朵拉比斯、玛恩摩洛斯、卡达鲁卡斯、蓝人龙、卡卡金宝；已开角色登入也会补送一次。捉到对应宠物、忠诚100后使用骑乘书即可骑乘。姆伊、奇宝骑乘书也会送，但目前骑乘名单未支援这两只，学了也骑不到，先留住不要用。",
      "新手包还送一隻朵拉比斯（1级、忠诚100、已设出战）：用朵拉比斯骑乘书学会即可骑乘，养到100级都够用；已开角色登入也会补送。这隻是绑定宠，不能交易、摆摊、宠物邮寄或丢出，也不计入宠物排行榜。",
      "不知道还差什么：宠物窗口的详细资料第一行会写这只能不能骑、还缺哪些条件。",
      "骑着打仗时人与骑宠攻防速合并、挨打分摊伤害，骑宠 HP 到 0 就落马；骑宠也分到经验，回复道具与咒术按两边缺多少的比例分。",
    ],
  },
  {
    id: "petguide", title: "可捉宠物",
    lines: [
      "野外可捉宠物共306种（其中302种目前遇得到，4种遇敌区被覆盖、暂时遇不到，页内有标示）。在游戏内指南「可捉宠物」页可按宠物名或地点繁简搜寻，看等级、主要地点坐标、出现稀有度与捕捉难度。",
      "捕捉难度分易捉、普通、难捉、极难、近乎捉不到；极难以下先打残血、催眠再捉。部分宠物要带指定道具才捉得到，页内有写明。",
    ],
  },
  {
    id: "certificates", title: "骑证取得",
    lines: CERTIFICATE_LINES,
  },
  {
    id: "party", title: "组队",
    lines: [
      "组队：对方开着「组队」开关（Ctrl+Q 游戏设定）时，面向他按画面上方的「组队」钮就加入他的队伍，最多 5 人；再按一次离队。",
      "队员跟着队长一格一格走，队长传送全队一起走；聊天可用队伍频道。",
      "状态窗口（Ctrl+S）的「队伍」钮切到队伍页，看自己、宠物与每个队员的 HP/MP，队长可以踢人。",
      "组队中不能交易、不能摆摊，要做这些先离队。传送员：只有自己加陪练时照用（陪练跟随传送），有真人队友先要离队。",
      "繁簡都通：NPC暗號、任務關鍵字、商店買賣口令、猜謎寫答案同寵物排行榜搜尋，繁體簡體打法都接受（例如「在卡坦有夢德」同「在卡坦有梦德」都入到）。",
      "战斗中按「求救」，别人面向你按画面上方的「参战」就能加入帮忙；加不进去的会变成观战。",
      "组队练级与打任务怪都比单人稳，尤其新手期先组队再走远路。",
      "世界频道（本线）与星球频道（所有线）新手一开始就能用，不用转生、等级或声望；每句之间隔 5 秒，找人组队或问问题可以直接喊。",
      "新手包：每个角色第一次登入会收到新手包（石币、基本装备、回复道具、记忆的羽毛、常用骑乘书）、「陪练公仔」与一隻朵拉比斯，已开的角色也会补送，每人只领一次。",
      "素材、合寵藥、藥草、精石、回复药同食物同种会疊埋一格（最多99），登入时散開的也会自动合併；裝備唔疊。商店買入「最多」會計埋現有疊嘅餘位，背包滿格但疊未滿都買得。加工疊加材料：右鍵標記，再撳加數量（顯示合成×N），Shift+右鍵減數量，唔使分割。",
      "卖疊加道具时预设全卖（例如99个一开就是99），数量窗有大按钮 -10／+10／全卖调整；买东西也有 +10／最多，不用逐个加。确认前会显示总价；金钱接近上限时会自动减少数量。",
      "批量丢弃：道具窗口左下按「批量丢弃」，勾选多格背包道具（叠着的整叠删），确认清单后一次直接删除；陪练公仔同特殊物品不能批量丢弃。",
      "陪练公仔：在道具栏点击，免费召唤1名「金牌陪练」入队助战，不消耗公仔、不限时间，最多同时4名；队长在队伍页踢走后可再次点击召唤。",
      "陪练等级与转生跟主人一样，最多0转100级；会自动攻击与治疗，打倒敌人的经验算主人的。陪练会跟主人騎寵外觀，戰鬥時出戰寵外觀同步出招（只係外觀，唔加傷害）。陪练不能打排位、决斗与世界Boss。",
    ],
  },
  {
    id: "rebirth", title: "转生条件与路线",
    lines: [
      "转生找精灵王：漆黑的洞窟地下 20 楼坐标 (31,28)，打败帖拉所依朵后传送过去；最多 6 转。",
      "条件：80 级以上、做完考古家任务（事件 39、40、42、46），带这一转的守护兽——1～4 转依次大地、水、火、风，5 转四只带齐。",
      "6 转再加：一只 2 转的乌力乌力/凯比/克克尔/威伯、事件 63、136、175、176、15 个魔界之门碎片。",
      "出发前把可分配点数加完；守护兽会被收走，并按出生村拿到一只转生宠物。",
      "转生后变回 1 级、经验归零，点数变成转生次数 × 10，任务旗标大部清掉可再做；原总和、主要任务与转生等级越高，新数值越高。",
      "路线：80 级后任务窗口会列「转生的条件·四个洞窟」，做齐后列「漆黑洞窟·找精灵王转生」并自动追踪，照提示走。",
      "宠物转生：带自己的 79 级玛蕾菲雅找精灵王，选 80 级以上、未转满 2 次的宠物（骑着不行），重算成长变回 1 级。",
    ],
  },
  {
    id: "events", title: "活动与公告",
    lines: [
      "服务器举办限时活动时，开始与结束会以公告通知：登录画面公告、聊天栏的世界频道讯息，以及上线时的提示。",
      "維護模式：GM 開維護後，登入頁公告第一頁同遊戲內頂部會長顯示維護公告（GM 可改文字），直到重新開放先消失；維護期間非 GM 唔入得，在線玩家會倒數存檔離線，GM/admin 可入內測試。",
      "活动内容（例如经验或掉落倍率、适用时段）以当次公告写明的为准；没有公告时就是平常的倍率，不要把活动当成常驻。",
      "看到活动公告先看清起止时间与条件，再决定要不要组队冲级或刷掉落；活动结束前留一点时间回村整理。",
      "离线挂机在刷怪区开启后下线累积（最少10分钟、上限8小时、效率50%）；收益按自身等级+10封顶，站到远高于自己等级的怪区也不会拿到全额经验、石币与掉落，出战宠与骑宠各自按自己等级封顶。",
      "平常的玩法节奏：任务窗口的可接任务、组队练级、抓宠与骑乘课程、家族与庄园，都是长期目标，不用等活动才开始。家族长老要30级或已转生、做完成人礼先可以俾族长指派，唔合資格選單會灰咗并讲明原因。大范围隨機位置嘅任務NPC（例如卡坦、天缺浪人）已改固定位置，唔使再成區搵。",
      "这份指南随时在画面左上「新手指南」钮打开；登录画面的「公告 / 新手教程」也有速览版。",
    ],
  },
];

/** 登录公告面板的内容（速览版，详细版在游戏内指南） */
export const LOGIN_ANNOUNCE: [string, string[]][] = [
  ["欢迎来到石器时代", ["使用账号与密码登录；新玩家请先注册账号。", "注册时填写的安全码可用于找回密码，请妥善保存。"]],
  ["新手速览", [
    "出生村先登记记录点、认护士与道具店，再按画面上方「任务查询」看可接任务。",
    "村子周边遇敌练级，每升一级在状态窗口（Ctrl+S）分配 3 点点数。",
    "战斗中按「捕捉」抓宠物：捉宠前打到残血、让它睡着再捉，成功率更高；宠物窗口 Ctrl+P 管出战与待命。",
    "新手包送常用骑乘书（拉奇鲁哥、朵拉比斯、玛恩摩洛斯、卡达鲁卡斯、蓝人龙、卡卡金宝），已开角色也会补送一次；宠物忠诚100后使用对应书，宠物窗口就有「骑乘」钮。姆伊、奇宝书目前未支援骑乘，先留住不要用。组队按画面上方「组队」钮（最多 5 人）。",
    "80 级以上做完考古家任务、带齐守护兽，可找精灵王转生；限时活动以公告为准。",
    "世界频道与星球频道新手一开始就能用（不用转生/等级/声望），每句之间隔 5 秒防刷屏；找人组队、问问题都可以直接喊。",
    "进游戏后按画面左上「新手指南」，有练级、宠物、骑乘、组队、转生、活动的详细说明。",
  ]],
  ["操作提示", ["电脑：鼠标点击移动，右键取消或拾取。", "手机/平板：可用虚拟摇杆与动作按钮（设定中可开关）。", "语言可在右上角切换繁体中文 / 简体中文。"]],
];

/** 登录「新手教程」面板：指南章节 + 全屏说明（分页面板逐页显示） */
export const LOGIN_TUTORIAL: [string, string[]][] = [
  ...GUIDE_SECTIONS.map((s): [string, string[]] => [s.title, s.lines]),
  ["电脑全屏", ["按浏览器全屏键或把窗口最大化，画面会自动填满宽屏。"]],
  ["Android 全屏", ["用浏览器菜单「加到主画面」，再从主画面图标打开。", "横放手机可获得更宽的游戏画面。"]],
  ["iOS 全屏", ["Safari 分享按钮 →「加到主画面」，再从主画面图标打开。", "横放并收起工具栏，底部按钮会避开安全区。"]],
];

// ---------------------------------------------------------------------------
// 第一次进游戏的提示横额：看过一次就记在 localStorage，之后不再出现（指南钮常驻左上）

export const GUIDE_SEEN_KEY = "sa.guide.seen.v1";
export function shouldShowGuideHint(seen: string | null): boolean { return seen !== "1"; }

/** 按全角字数折行（指南窗口内容栏用；半角算半个字） */
export function wrapGuideText(text: string, maxChars: number): string[] {
  const out: string[] = [];
  let line = "", w = 0;
  for (const ch of text) {
    const cw = ch.charCodeAt(0) < 0x100 ? 0.5 : 1;
    if (line && w + cw > maxChars) { out.push(line); line = ""; w = 0; }
    line += ch; w += cw;
  }
  if (line) out.push(line);
  return out;
}

/** 指南窗口內容欄每頁行數：Y+64 起、行距19，17行尾行 Y+368，分頁掣 Y+406、頁腳 Y+436，唔重疊 */
export const GUIDE_ROWS_PER_PAGE = 17;

/** 章節內容折行分頁：段與段之間空一行；每頁最多 rows 行，頁首/頁尾唔留空行，唔丟字 */
export function guideSectionPages(lines: string[], rows = GUIDE_ROWS_PER_PAGE, maxChars = 27): string[][] {
  const wrapped = lines.flatMap((l) => [...wrapGuideText(l, maxChars), ""]);
  const pages: string[][] = [];
  for (let i = 0; i < wrapped.length; i += rows) {
    const page = wrapped.slice(i, i + rows);
    while (page.length && page[0] === "") page.shift();
    while (page.length && page[page.length - 1] === "") page.pop();
    if (page.length) pages.push(page);
  }
  return pages.length ? pages : [[]];
}

/**
 * 登入公告/教學面板分頁：按面板實際闊高將長小節拆做多頁（續頁標「（续）」），
 * 每頁 body 已折行、最多 rowsPerPage 行，長內容唔再俾面板底截斷。
 */
export function paginateInfoPages(pages: [string, string[]][], maxChars: number, rowsPerPage: number): [string, string[]][] {
  const out: [string, string[]][] = [];
  for (const [head, body] of pages) {
    const chunks = guideSectionPages(body, Math.max(1, rowsPerPage), Math.max(8, maxChars));
    chunks.forEach((chunk, i) => out.push([i === 0 ? head : `${head}（续）`, chunk]));
  }
  return out.length ? out : [["", []]];
}

const W = 9, H = 10;             // 指南窗口 576×480（800 置中坐标）
const X = (800 - W * 64) / 2, Y = 56;

export class GuideWindow {
  open = false;
  private section = 0;
  private tpCat: "town" | "cave" | "level" = "town";
  private tpPage = 0;
  private petPage = 0;
  private petQuery = "";
  private petSearch: InputBox | null = null;
  private certPage = 0;
  private page = 0; // 一般章節分頁（長章節逐頁睇，唔截斷）
  private seen: boolean;
  private who: () => { level: number; trans: number };
  private sendCmd: (text: string) => void;
  constructor(who: () => { level: number; trans: number } = () => ({ level: 1, trans: 0 }),
              sendCmd: (text: string) => void = () => {}) {
    this.who = who;
    this.sendCmd = sendCmd;
    let v: string | null = null;
    try { v = localStorage.getItem(GUIDE_SEEN_KEY); } catch { /* 无痕模式等读不了，当没看过 */ }
    this.seen = !shouldShowGuideHint(v);
  }
  private markSeen() {
    this.seen = true;
    try { localStorage.setItem(GUIDE_SEEN_KEY, "1"); } catch { /* 存不了就算了，今次有效 */ }
  }
  toggle() { this.open = !this.open; if (this.open) { this.page = 0; this.markSeen(); } else this.removePetSearch(); }
  private removePetSearch() { this.petSearch?.remove(); this.petSearch = null; }
  close() { this.open = false; this.removePetSearch(); }
  /** 直接開傳送列表頁（左上快捷入口） */
  openTeleport() {
    this.section = GUIDE_SECTIONS.findIndex((s) => s.id === "teleport");
    this.open = true;
    this.markSeen();
  }

  /** 左上常驻入口钮 + 第一次的提示横额（真坐标、origin 0 区段内调用；不挡其他操作） */
  frameEntry(ui: Ui) {
    // 左上三掣直排共用 shortcuts.ts 版面：指南／傳送／組隊招募（fieldpanel）互不重疊
    const layout = shortcutLayout(VIEW_W);
    const entry = (r: ShortcutRect, id: string, label: string, fill: string, hoverFill: string, border: string, tip: string, act: () => void) => {
      const hover = ui.hovered(id);
      ui.box(r.x, r.y, r.x + r.w, r.y + r.h, hover ? hoverFill : fill, true);
      ui.box(r.x, r.y, r.x + r.w, r.y + r.h, border, false);
      ui.hitBox(r.x, r.y, r.x + r.w, r.y + r.h, id, false); // 成個掣都撳得到（觸控）
      const tx = r.x + Math.max(6, (r.w - measure(display(label))) / 2); // 文字置中，唔貼邊唔切字
      ui.text(tx, r.y + 7, label, FONT.YELLOW);
      if (hover) ui.bottomLine = tip;
      if (ui.clicked(id)) act();
    };
    entry(layout.guide, "guide-open", "新手指南", "rgba(74,48,24,0.92)", "rgba(138,90,43,0.95)", "#e6c078",
      "练级路线、宠物捕捉与交换、骑乘、组队、转生与活动的说明。", () => this.toggle());
    entry(layout.teleport, "guide-teleport-open", "传送列表", "rgba(24,48,74,0.92)", "rgba(43,90,138,0.95)", "#78c0e6",
      "一按传送去各大城镇与洞穴入口（洞穴只到最上层）。", () => this.openTeleport());
    if (this.seen || this.open) return;
    // 提示横额：置中一条，只占自己的热区，点「知道了」或打开指南就不再出现
    const hw = Math.min(560, VIEW_W - 32), hx = (VIEW_W - hw) / 2, hy = 100;
    ui.box(hx, hy, hx + hw, hy + 58, "rgba(12,10,8,0.88)", true);
    ui.box(hx, hy, hx + hw, hy + 58, "#c8a060", false);
    ui.text(hx + 18, hy + 10, "第一次来？先看新手指南：练级、抓宠、骑乘、组队、转生一次讲清。", FONT.WHITE);
    if (ui.text(hx + 18, hy + 34, "【 打开新手指南 】", FONT.YELLOW, "guide-hint-open")) { this.open = true; this.markSeen(); }
    if (ui.text(hx + hw - 110, hy + 34, "【 知道了 】", FONT.AQUA, "guide-hint-close")) this.markSeen();
  }

  /** 指南窗口本体（800 置中坐标）：左栏章节、右栏内容，随时可关 */
  frameWindow(ui: Ui, rects: [number, number, number, number][]) {
    if (!this.open) return;
    ui.originX = viewOx();
    // 撳窗口外任何位置關閉（手機唔使搵細掣）：全畫面熱區先登記，窗口同掣之後登記喺上面，
    // 撳窗口入面唔會誤閂；開指南嗰下點擊嘅熱區係入口掣，唔會即開即閂
    ui.hitBox(-viewOx(), 0, VIEW_W - viewOx(), 600, "guide-outside", false);
    ui.window(X, Y, W, H, "guide-wnd");
    rects.push([X + viewOx(), Y, X + viewOx() + W * 64, Y + H * 48]);
    ui.box(X + 22, Y + 14, X + W * 64 - 22, Y + H * 48 - 14, "rgba(0,0,0,0.45)", true);
    ui.text(X + 36, Y + 24, "新手指南", FONT.YELLOW, undefined, 18);
    // 右上角大 ✕（44×44，手機㩒得到），同底部「關閉」一樣閂窗
    ui.box(X + W * 64 - 58, Y + 10, X + W * 64 - 14, Y + 54, ui.hovered("guide-close-x") ? "rgba(138,90,43,0.95)" : "rgba(74,48,24,0.92)", true);
    ui.box(X + W * 64 - 58, Y + 10, X + W * 64 - 14, Y + 54, "#e6c078", false);
    ui.hitBox(X + W * 64 - 58, Y + 10, X + W * 64 - 14, Y + 54, "guide-close-x", false);
    ui.text(X + W * 64 - 44, Y + 23, "×", FONT.YELLOW, undefined, 18);
    if (ui.clicked("guide-outside") || ui.clicked("guide-close-x")) { this.close(); return; }
    GUIDE_SECTIONS.forEach((s, i) => {
      const ty = Y + 64 + i * 34, on = i === this.section;
      if (on) ui.box(X + 30, ty - 5, X + 150, ty + 21, "rgba(200,160,96,0.35)", true);
      if (ui.text(X + 38, ty, on ? `【${s.title}】` : `　${s.title}`, on ? FONT.YELLOW : FONT.AQUA, `guide-tab${i}`)) { this.section = i; this.page = 0; if (s.id !== "petguide") this.removePetSearch(); }
    });
    const s = GUIDE_SECTIONS[this.section];
    if (s.id === "leveling") { this.frameLeveling(ui); return; }
    if (s.id === "teleport") { this.frameTeleport(ui); return; }
    if (s.id === "petguide") { this.framePetGuide(ui); return; }
    if (s.id === "certificates") { this.frameCertificates(ui); return; }
    const pages = guideSectionPages(s.lines);
    this.page = Math.max(0, Math.min(this.page, pages.length - 1));
    let cy = Y + 64;
    for (const part of pages[this.page]) {
      if (part) ui.text(X + 168, cy, part, FONT.WHITE);
      cy += 19;
    }
    if (pages.length > 1) {
      const py = Y + H * 48 - 74;
      ui.hitBox(X + 162, py - 6, X + 258, py + 22, "guide-prev", false);
      if (ui.text(X + 168, py, "【上一页】", this.page > 0 ? FONT.AQUA : FONT.GRAY, "guide-prev")) this.page = Math.max(0, this.page - 1);
      ui.text(X + 268, py, `${this.page + 1}/${pages.length}`, FONT.WHITE);
      ui.hitBox(X + 322, py - 6, X + 418, py + 22, "guide-next", false);
      if (ui.text(X + 328, py, "【下一页】", this.page < pages.length - 1 ? FONT.AQUA : FONT.GRAY, "guide-next")) this.page = Math.min(pages.length - 1, this.page + 1);
    }
    ui.text(X + 36, Y + H * 48 - 44, "内容以游戏内实际设定与公告为准。", FONT.GRAY);
    ui.hitBox(X + W * 64 - 124, Y + H * 48 - 54, X + W * 64 - 24, Y + H * 48 - 14, "guide-close", false);
    if (ui.text(X + W * 64 - 110, Y + H * 48 - 44, "关　闭", FONT.AQUA, "guide-close")) this.close();
  }

  /** 練級頁：目前轉生/等級、按等級推薦地點（高亮）、一按傳送（服務端驗證） */
  private frameLeveling(ui: Ui) {
    const { level, trans } = this.who();
    const rec = recommendedSpot(level);
    let cy = Y + 56;
    ui.text(X + 168, cy, `目前：${trans}轉 Lv.${level}`, FONT.AQUA, undefined, 16); cy += 24;
    ui.text(X + 168, cy, "先開自動戰鬥+快速戰鬥，補血、補氣百分比可分開調。", FONT.WHITE); cy += 20;
    ui.text(X + 168, cy, "新手包陪練公仔：點擊召喚金牌陪練（最多4名）。", FONT.WHITE); cy += 26;
    LEVEL_SPOTS.forEach((spot, i) => {
      const on = i === rec;
      if (on) ui.box(X + 162, cy - 4, X + W * 64 - 30, cy + 22, "rgba(200,140,40,0.35)", true);
      ui.text(X + 168, cy, `${spot.min}-${spot.max}級${on ? "【推薦】" : ""} ${spot.name}（敵人約${spot.enemy}級）`,
        on ? FONT.YELLOW : FONT.WHITE);
      if (ui.text(X + W * 64 - 118, cy, "【傳送】", FONT.AQUA, `guide-spot${i}`)) {
        this.sendCmd(`/levelspot ${i + 1}`);
        this.close();
      }
      cy += 24;
    });
    for (const part of wrapGuideText(LEVEL_SPOTS[rec].note, 27)) { ui.text(X + 168, cy, part, FONT.GRAY); cy += 19; }
    if (ui.text(X + 168, cy, `【立即傳送：${LEVEL_SPOTS[rec].name}】`, FONT.YELLOW, "guide-spot-rec")) {
      this.sendCmd("/levelspot");
      this.close();
    }
    cy += 22;
    ui.text(X + 168, cy, "冷卻30秒，戰鬥中不能傳送。", FONT.GRAY);
    ui.text(X + 36, Y + H * 48 - 44, "內容以遊戲內實際設定與公告為準。", FONT.GRAY);
    ui.hitBox(X + W * 64 - 124, Y + H * 48 - 54, X + W * 64 - 24, Y + H * 48 - 14, "guide-close", false);
    if (ui.text(X + W * 64 - 110, Y + H * 48 - 44, "關　閉", FONT.AQUA, "guide-close")) this.close();
  }
  /** 傳送列表頁：城鎮／洞穴（只限入口層）／練功地點，一按傳送（服務端驗證） */
  private frameTeleport(ui: Ui) {
    const { level, trans } = this.who();
    let cy = Y + 56;
    ui.text(X + 168, cy, `目前：${trans}轉 Lv.${level}　洞穴只傳送到最上層入口`, FONT.AQUA, undefined, 16); cy += 28;
    const tabs: ["town" | "cave" | "level", string][] = [["town", "城鎮"], ["cave", "洞穴"], ["level", "練功地點"]];
    let tx = X + 168;
    for (const [cat, label] of tabs) {
      const on = this.tpCat === cat;
      if (on) ui.box(tx - 4, cy - 4, tx + 86, cy + 22, "rgba(200,140,40,0.35)", true);
      if (ui.text(tx, cy, on ? `【${label}】` : `　${label}`, on ? FONT.YELLOW : FONT.AQUA, `guide-tp-tab-${cat}`)) {
        this.tpCat = cat; this.tpPage = 0;
      }
      tx += 96;
    }
    cy += 32;
    if (this.tpCat === "level") {
      const rec = recommendedSpot(level);
      LEVEL_SPOTS.forEach((spot, i) => {
        const on = i === rec;
        if (on) ui.box(X + 162, cy - 4, X + W * 64 - 30, cy + 22, "rgba(200,140,40,0.35)", true);
        ui.text(X + 168, cy, `${spot.min}-${spot.max}級${on ? "【推薦】" : ""} ${spot.name}`, on ? FONT.YELLOW : FONT.WHITE);
        if (ui.text(X + W * 64 - 118, cy, "【傳送】", FONT.AQUA, `guide-tp-spot${i}`)) {
          this.sendCmd(`/levelspot ${i + 1}`); this.close();
        }
        cy += 26;
      });
    } else {
      const list = filterDests(this.tpCat);
      this.tpPage = clampDestPage(this.tpPage, list.length);
      const page = list.slice(this.tpPage * TELEPORT_PAGE, (this.tpPage + 1) * TELEPORT_PAGE);
      page.forEach((d, i) => {
        const on = destRecommended(d, level);
        if (on) ui.box(X + 162, cy - 4, X + W * 64 - 30, cy + 22, "rgba(200,140,40,0.35)", true);
        const rec = d.min > 0 ? `（推薦${d.min}-${d.max}級）` : "";
        const label = `${d.name}${rec}`;
        ui.text(X + 168, cy, label.length + (d.note?.length ?? 0) <= 24 && d.note ? `${label} ${d.note}` : label,
          on ? FONT.YELLOW : FONT.WHITE);
        if (ui.text(X + W * 64 - 118, cy, "【傳送】", FONT.AQUA, `guide-tp-${d.id}`)) {
          this.sendCmd(`/tp ${d.id}`); this.close();
        }
        cy += 26;
      });
      cy += 4;
      const pages = destPages(list.length);
      if (pages > 1) {
        if (ui.text(X + 168, cy, "【上一頁】", FONT.AQUA, "guide-tp-prev")) this.tpPage = clampDestPage(this.tpPage - 1, list.length);
        ui.text(X + 268, cy, `${this.tpPage + 1}/${pages}`, FONT.WHITE);
        if (ui.text(X + 328, cy, "【下一頁】", FONT.AQUA, "guide-tp-next")) this.tpPage = clampDestPage(this.tpPage + 1, list.length);
        cy += 26;
      }
    }
    ui.text(X + 168, cy, "冷卻30秒；隊長傳送全隊與陪練跟隨。搜尋：/tp list 關鍵字", FONT.GRAY);
    ui.text(X + 36, Y + H * 48 - 44, "內容以遊戲內實際設定與公告為準。", FONT.GRAY);
    ui.hitBox(X + W * 64 - 124, Y + H * 48 - 54, X + W * 64 - 24, Y + H * 48 - 14, "guide-close", false);
    if (ui.text(X + W * 64 - 110, Y + H * 48 - 44, "關　閉", FONT.AQUA, "guide-close")) this.close();
  }
  /** 可捉寵物頁：繁簡搜尋（名/地點）+ 分頁，每隻兩行（等級/難度 + 主要地點座標） */
  private framePetGuide(ui: Ui) {
    let cy = Y + 56;
    ui.text(X + 168, cy, "共306种（302种遇得到，4种暂时遇不到）", FONT.AQUA, undefined, 16); cy += 28;
    const canvas = document.getElementById("view") as HTMLCanvasElement | null;
    if (canvas && !this.petSearch) {
      this.petSearch = new InputBox(canvas, X + 172, cy + 3, 220, 20, { maxLength: 20, placeholder: "搜索宠物名或地点" });
      this.petSearch.el.value = this.petQuery;
      this.petSearch.el.addEventListener("keydown", (e) => { e.stopPropagation(); if (e.key === "Escape") this.close(); });
    } else this.petSearch?.setRect(X + 172, cy + 3, 220, 20);
    ui.box(X + 168, cy, X + 396, cy + 26, "rgba(255,255,255,0.35)", false);
    if (this.petSearch && this.petSearch.el.value !== this.petQuery) { this.petQuery = this.petSearch.el.value; this.petPage = 0; }
    const list = filterPetGuide(this.petQuery);
    const pages = Math.max(1, Math.ceil(list.length / PETGUIDE_PAGE));
    this.petPage = Math.max(0, Math.min(this.petPage, pages - 1));
    ui.text(X + 408, cy + 4, `${list.length}种`, FONT.GRAY);
    cy += 34;
    for (const entry of list.slice(this.petPage * PETGUIDE_PAGE, (this.petPage + 1) * PETGUIDE_PAGE)) {
      const [head, loc] = petGuideLines(entry);
      ui.text(X + 168, cy, head, entry.available ? FONT.YELLOW : FONT.GRAY); cy += 16;
      for (const part of wrapGuideText(loc, 27)) { ui.text(X + 180, cy, part, FONT.WHITE); cy += 15; }
      cy += 2;
    }
    if (!list.length) ui.text(X + 168, cy, "找不到，换个名字或地点试试。", FONT.GRAY);
    cy = Y + H * 48 - 64;
    if (ui.text(X + 168, cy, "【上一页】", FONT.AQUA, "guide-pet-prev")) this.petPage = Math.max(0, this.petPage - 1);
    ui.text(X + 268, cy, `${this.petPage + 1}/${pages}`, FONT.WHITE);
    if (ui.text(X + 328, cy, "【下一页】", FONT.AQUA, "guide-pet-next")) this.petPage = Math.min(pages - 1, this.petPage + 1);
    ui.text(X + 36, Y + H * 48 - 44, "坐标为遇敌区范围；稀有度按队伍权重估算。", FONT.GRAY);
    ui.hitBox(X + W * 64 - 124, Y + H * 48 - 54, X + W * 64 - 24, Y + H * 48 - 14, "guide-close", false);
    if (ui.text(X + W * 64 - 110, Y + H * 48 - 44, "关　闭", FONT.AQUA, "guide-close")) this.close();
  }
  /** 騎證頁：拎得到／免證／未開放，分頁顯示 */
  private frameCertificates(ui: Ui) {
    let cy = Y + 56;
    ui.text(X + 168, cy, "哪些骑证拿得到、怎样拿", FONT.AQUA, undefined, 16); cy += 30;
    const wrapped = CERTIFICATE_LINES.flatMap((l) => [...wrapGuideText(l, 27), ""]);
    const per = 17, pages = Math.max(1, Math.ceil(wrapped.length / per));
    this.certPage = Math.max(0, Math.min(this.certPage, pages - 1));
    for (const part of wrapped.slice(this.certPage * per, (this.certPage + 1) * per)) {
      if (part) ui.text(X + 168, cy, part, part.startsWith("【") ? FONT.YELLOW : FONT.WHITE);
      cy += 19;
    }
    cy = Y + H * 48 - 74;
    if (pages > 1) {
      if (ui.text(X + 168, cy, "【上一页】", FONT.AQUA, "guide-cert-prev")) this.certPage = Math.max(0, this.certPage - 1);
      ui.text(X + 268, cy, `${this.certPage + 1}/${pages}`, FONT.WHITE);
      if (ui.text(X + 328, cy, "【下一页】", FONT.AQUA, "guide-cert-next")) this.certPage = Math.min(pages - 1, this.certPage + 1);
    }
    ui.text(X + 36, Y + H * 48 - 44, "内容以游戏内实际设定与公告为准。", FONT.GRAY);
    ui.hitBox(X + W * 64 - 124, Y + H * 48 - 54, X + W * 64 - 24, Y + H * 48 - 14, "guide-close", false);
    if (ui.text(X + W * 64 - 110, Y + H * 48 - 44, "关　闭", FONT.AQUA, "guide-close")) this.close();
  }
}
