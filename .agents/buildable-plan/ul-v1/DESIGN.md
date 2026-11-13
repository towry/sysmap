# UL v1：单源术语、按需读取与隔离预发布

本设计服务于人与 Agent 的领域沟通：机器可加载所有登记源，但默认只向读者返回所选范围；定义不复制到架构节点，中文与英文名称共享同一个概念。实施结构以根目录 `system.smap` 为准；正常/失败行为见 `ul-read.mmd`、`ul-prerelease.mmd`。本文记录冻结契约，实施状态与验收记录见 `PLAN.md`。

**当前状态：M1/M2已实现并通过本机验收，发布与真实项目试点待授权。** C3已修正SR1–SR3：字段选择与容量分离、full不改变页身份、范围发现包含权威description；反例投影见PLAN.md“本轮自行审查”，产品检查见“实施验收记录”。存储C1、加载C2和预发布C4不变。本机软件检查不代表真实Agent沟通效果验证。

## 目标与验收链

| 用户需要 | 可观察能力 | 所有者与契约 | 验收证据 |
| --- | --- | --- | --- |
| 不读完整词库即可交流 | 范围目录→领域目录→单条；有界检索 | cli / reports，经 cli→loader→vocab→model | CLI stdout 没有无关完整定义；分页可遍历且无漏项 |
| 中文交流能对应英文代码用词 | 多语规范名称/别名检索同一 ID | vocab 的 names/aliases；reports→model | 中英文名和别名查询同一 ID，输出权威语言及必要限制 |
| 只改一处，无同步副本 | JSON 唯一源，节点只存 ID | loader→vocab；render→model；serve→loader | 改源后 CLI/serve/新 build 一致，坏源保留完整 last-good |
| 维护不会产生断链和隐蔽误读 | 严格解码、身份/引用诊断、完整核心读取 | checker→vocab；reports 的预算契约 | 重复键/ID、坏引用失败；限制位于尾部也不被截断 |
| 安全地在真实项目试验 | 固定 main 提交的独立 prerelease | distribution→installer | 精确版本安装成功、latest 不变、原稳定二进制不变 |

组合所有者为现有 `loader / Load`；端到端验收负责人为实施主线程。没有采用新框架，Go 标准库 `encoding/json` 是叶级解码器，不是新的组合平台。`vocab` 独立解码/校验可由临时目录虚构文件直接验证；reports 经真实 CLI 验证；render 经现有 Go/Node viewer 检查与浏览器验证；distribution 经已批准的公开 prerelease、匿名安装和资产检查验证。

不包括全文双语翻译、自动翻译写回、向量检索、数据库、持久索引、后台同步器、网页编辑器和自动证明业务含义正确。不把跨语言名称等同于翻译完整规则。试点效果尚未测量。

## 为什么需要这些机制

| 决策 | 不做或更简单方案为何不足 | 依据与成本/撤除条件 |
| --- | --- | --- |
| 一个上下文一个 JSON，显式登记 | 自由 detail 没有独立概念身份；内联完整词库让读地图时读入全部散文 | 用户要求按领域按需读取；`text.go:538` Find 只搜节点。标准库、无新依赖；增加 schema/引用维护。若只有极少一次性词汇，可不采用本功能 |
| 新增 `vocab` owner，而非节点类型 | 概念可被多个节点使用，业务上下文不等于架构挂载；现有 model 是共享契约而非散文解码所有者 | `compose.go:241-280` 会前缀化节点/流程。新模块只负责术语源，不另造加载器或注册服务 |
| 同一 Load 与 hash | 另做页面词库加载会有两个当前版本和错误恢复入口 | `file.go:30-69` Load/source，`serve.go:43-104` last-good；只追加登记输入，维护成本局限于原链 |
| 保留字段位置及拒绝重复 JSON 键 | Decoder 的未知字段开关既不拒绝重复对象键，也不给所有语义错误准确行号 | 标准库 token 流/InputOffset 能提供位置；需一个源位置表，非通用 JSON AST。仅对本 schema 遍历，未知/重复字段立即报错 |
| 格式3显式 opt-in | 偷改 format2 让同一文件在不同二进制上有不同含义 | `parse.go:74-83` 显式支持1/2；`compose.go:235-238` 禁混挂。沿用已有格式机制，所有旧分支需审查，不新增迁移引擎 |
| 核心记录原子输出 | 现有通用1000字符截断会藏掉尾部例外；硬限源记录长度逼用户删规则 | `main.go` writeOutput；新增行为仅限 vocab 与 find 的术语分组，不全局重构输出 |
| 独立 prerelease 工作流 | 当前 release.yml 写入可变 latest，不能拿它试发且声称稳定渠道不受影响 | public workflow main=`4b24ef41096adf267e480d7a29a9e3485b1bf44d`，只读 gh api 已核对；沿用构建/资产约束，增加一个手动工作流，不改默认安装路径 |

事实入口：`gh api repos/towry/sysmap-cli/contents/.github/workflows/release.yml --jq '.content' | base64 --decode`；`gh api repos/towry/sysmap-cli/releases/latest --jq '{tag_name,prerelease,assets:[.assets[].name]}'` 本轮返回 `latest`、`false`、四归档+checksums+install。`install.sh:9-13,57-88` 已支持精确标签与独立目录。现有资产规则和权限来自根 `AGENTS.md` 及分发迁移的明确决定：私有源码只读 PAT，公开发布使用公共仓库 GITHUB_TOKEN，主分支构建，不向公开仓库存源码。

DDD 语义依据：[Evans Reference](https://www.domainlanguage.com/ddd/reference/)、[Fowler UL](https://martinfowler.com/bliki/UbiquitousLanguage.html)、[Bounded Context](https://martinfowler.com/bliki/BoundedContext.html)。UL 随业务边界确定，中文/英文并非两个业务上下文。

## C1：持久化 schema 与身份

语义所有者为 `vocab`；共享 Go 类型的唯一写入者为 ws-spine（`model.go`），后续生产/消费方只读该契约。JSON 与 CLI 字段用同一名字，不增加手写摘要字段。

```json
{
  "schema": 1,
  "context": {
    "id": "sales",
    "language": "zh-CN",
    "names": {"zh-CN": "销售", "en": "Sales"},
    "description": "订单确认与停止履约，不涵盖仓储出库。"
  },
  "terms": [{
    "id": "cancel_order",
    "names": {"zh-CN": "取消订单", "en": "Cancel order"},
    "aliases": {"zh-CN": ["撤单"], "en": ["Cancel purchase"]},
    "definition": "停止尚未履约的订单继续履约。",
    "exclusions": ["已收款时，取消不代表退款完成。"],
    "distinctions": [{"term": "sales.refund", "note": "退款处理款项，取消处理履约。"}],
    "examples": ["尚未发货订单取消后，退款仍可能处理中。"],
    "refs": ["src/orders.go#Cancel"],
    "caveats": ["unverified: 客服场景尚未核对"]
  }, {
    "id": "refund",
    "names": {"zh-CN": "退款", "en": "Refund"},
    "definition": "退回已收取的款项。"
  }]
}
```

这是虚构 schema 示例，`refs` 仅在对应虚构测试仓库创建代码后执行 `--refs`，不是本仓真实业务资料。

- 必填：schema=1；context 的 id/language/names/description；terms 数组可空；每条 id/names/definition。id 与本仓 idPat 一致为 `[A-Za-z0-9_-]+`，禁止点号；完整 ID 恰有一个点。title/summary/手工 nodes 均无字段。
- 可选：术语 aliases、exclusions、distinctions、examples、refs、caveats；缺省等价空数组/映射。字段类型固定，null 不视作缺省；空的实际字符串、空引用、重复字段、未知字段/schema 拒绝，不默默吃掉笔误。
- language/names/aliases 语言标签按大小写不敏感键比较；重复的等价语言键报错，不因 `zh-cn` 单独出现而报语义无效。必有 names[language]，其他语种可缺；不根据进程 locale 改写持久化名称。
- 全文 prose（definition、exclusions、辨析、examples、context.description）使用 context.language。一条概念一个权威原文。names 含已确认的等价名称；同词异义保留独立 ID，禁止用翻译把不同含义合并。
- 名称/别名重名不是结构错误，不增加会让 `--strict` 无法维护合法同词多义的 warning。查询返回所有候选并标注 ID 与命中字段，不静默挑第一条；不为此扩展现有 Diag 级别。
- `distinctions[].term` 只存完整ID；目标不存在是错误；note 必填，完整核心读取不可遗漏。caveats 只接受非空 `open:` / `unverified:`，用于 find --caveats 聚合，不能作为非结构化任意字段存储。
- 新增/改名只改源。含义相同保留ID、旧称进aliases；概念拆分必须建新ID并处理引用；删除导致的存活节点/辨析断链报错。删除节点沿用已有 removed 规则；accept 不删除或改写 JSON。
- 不对正确长定义施加固定字符合法性上限；输出预算是读取行为，不是领域建模限制。

## C2：地图格式、加载、诊断与兼容

format3 加入顶层 `vocab "relative/path.json"`（仅双引号、无转义或换行的仓库相对路径）及节点 `| terms: sales.cancel_order, sales.refund`。vocab 在文件头版本注释后、首个 flow 之前的列0顶层位置允许出现；system 声明可选，若存在则 vocab 在其后；terms 可重复行合并去重，不能用于 edge/flow。未登记不扫描。格式1/2不支持vocab语句；旧文件若已有普通`| terms:`详情，保持原有自由文本行为，不赋予UL引用语义或新增断链校验。无UL的旧文件解析/检查/输出不改变。

新格式3继承格式2的 access、删除、计划边、metadata 等全部语义；实施必须审查所有 `format2()`、`Format == "2"`、`!= "2"` 分支，不能只放行头部。挂载按**有效格式兼容类**比较：未声明与显式1同属legacy类，2与3各自独立；保留未声明根图挂载format1子图的既有行为（`smap_test.go:2479` TestFileVersionsInMountedMaps）。format3不能混挂旧格式，同一次试点把整个可达树显式迁移到3，不修改真实代码；不能用声明字符串全等代替兼容类比较。

源路径先相对声明文件解析，再按现有 readDiagram 的仓库根回退；禁止绝对路径、URL、越过仓库根或符号链接逃逸。实际规范路径去重；同一文件多次登记/挂载只解码一次，跨文件相同 context.id 报冲突。节点mount前缀不改 context.term；反向 nodes 按最终 m.Order 派生，不写回 JSON。子图独立 check 时自带所需 vocab 登记；不要依赖根地图隐式提供。

Load 接口不变：组合地图后加载已登记源、解析词条并检查关联，再返回统一 Model、诊断与完整 source。源 bytes 纳入现有 hash；失败不得混用新地图+旧词库；CLI 失败，serve 维持完整 last-good 并显示错误。没有登记源时 source/hash/JSON 附加字段不变化。

已登记sidecar的缺失/不可读/解码失败均返回带File的error级Diag，而非绕过HasErrors的顶层Go error，才能进入serve.go:53-66既有last-good分支；首次没有可用快照时明确失败。sidecar不放进m.Files（AcceptFiles只应写.smap），单地图也不能让finish清掉JSON诊断的File；维护输入顺序/位置属于ws-core，不改serve生产代码。

JSON token 遍历同时保留对象键/记录起点 offset→line；拒绝重复对象键、未知键、尾随第二个 JSON 值。语法错误用 SyntaxError.Offset；语义错误用字段位置。诊断至少包含具体文件、1-based行、context/term/字段地址和原因；不要只报告登记行。术语refs是相对其JSON所在仓库根的现有 path[#Symbol|:line] 证据，复用 CheckReferences 的路径/锚点规则，绝不加入 annotationOwners。

最低CLI为将来发布的 `v0.3.0-ul.1` 或后续同契约版本，正式版目标v0.3.0；这是本次版本建议，发布前检查tag冲突，不是既存版本。源码版本同时在`version`和预发布manifest标识；不在 sysmap-reviewed-with 写 prerelease（当前字段只接受stable）。支持1/2的新二进制不强迫迁移无UL地图。已核对v0.2.1拒绝format3，但更旧CLI可能忽略未知头部，不能承诺所有历史版本安全拒绝；试点必须显式调用预发布路径并先检查version和vocab帮助。

## C3：检索、预算与稳定输出

精确选择器：`vocab` 列上下文、`vocab sales` 列该上下文术语、`vocab sales.cancel_order` 取单条。裸 `order` 只被解释为 context ID，找术语使用 `--find`，不靠猜测回退。

vocab 接受 `--find <q> [--context <id>]`、`--part core|examples|aliases|refs|nodes`、`--page <positive-int>`、`--full`、`--json` 和现有显式地图路径参数。精确选择器与 --find 互斥；--context 只用于 --find；--part 只用于精确术语ID，默认core；--page 只用于目录/搜索或非core分部。无效组合exit2。--full只解除所选结果的长度限制，不改变字段、页边界或条数，也不导出全库。

- 有界输出：目录/搜索/非core分部每页至多10条，默认实际stdout至多1000 Unicode rune（文本包含续读提示，JSON包含键、转义和信封）。两种编码均保留完整记录，不缩写名称、不输出半条定义。超限页exit2、stdout为空，stderr给保留选择器、part、page、地图路径及JSON模式的精确重试命令，仅添加--full；空结果也须遵守预算。
- 稳定分页：始终在默认1000 rune预算下划分页，--full复用同一分区。按稳定顺序贪心装入至多10条，候选编码须预留该结果总条数位宽下最坏的页码/续读元数据空间（包含null和无下一页文本变体），再检查最终实际编码；单个记录独自仍超限时独占一页，普通读取拒绝该页，--full只展开原页。文本与JSON可有不同分区；同查询、同part、同编码、不变源时页身份不变。页越界返回空items/next_page=null。--full下也不合并小页或跳过超限页；源更新后分页可能改变，重新检索，不承诺跨编辑快照稳定。
- 单条core原子核心：完整ID、上下文及其完整description适用范围、所有规范名、权威语言、definition、exclusions、distinctions、caveats，以及examples_count/aliases_count/refs_count/node_count。默认和--full都不包含可选长内容；超1000 rune时同样exit2且stdout为空，只对该核心加--full即可完整读取。
- 可选内容统一按需选取：`vocab <ctx.term> --part examples|aliases|refs|nodes [--page N] [--json]`，每次只选择一个分部，并沿用上述分页。examples按源顺序；aliases按语言键排序、同语言保持源顺序；refs按源顺序；nodes按最终m.Order。核心只给各分部计数与入口，不因--full展开例子、别名、证据或架构节点。
- JSON信封：`schema`=1、`kind`=contexts/terms/matches/term/examples/aliases/refs/nodes，`items`数组、`page`、`next_page`、`total`；core的kind=term、items长度1、page=1、next_page=null、total=1；非core的total只计该分部记录。语言映射保持结构；无匹配items=[]。
- JSON各项只投影选中的视图：contexts项为id/names/language/description/term_count/node_count；terms项为完整id/names；matches项为type/id/names/matched_field（一个确定的首次命中字段，不复制整段命中定义），type=context时另含完整description；examples项为text，aliases项为language/name，refs项为ref，nodes项为id/title；term项只含上文完整核心与计数。文本也展示上下文的完整description。目录与搜索绝不编码术语definition；--full不改变上述投影。
- 完整ID、名称/别名、context.description、definition、exclusions、distinctions.note做确定性、大小写不敏感substring匹配；不按机器locale分词、不自动翻译、不搜长examples/refs。匹配项返回实际字段与名称命中，按context ID、term ID排序；同概念多字段/语言命中只返回一次。查询仅命中上下文说明时返回上下文候选，不把该上下文所有词条算作命中。
- `find <q>`保留节点结果并追加独立术语命中分组：有两类命中时各保留至少一个完整ID，报告两类总数/省略数量；术语继续命令为`vocab --find <q>`。仅有单类时可使用剩余预算。旧无UL find输出不改。
- `show` 和 `impact`仅显示相关完整ID+规范名称；`find --caveats`新增术语来源。旧命令JSON不重新定义整体信封；viewer/通用json只在有UL时附加vocabulary数据。
- 退出码：0=有效读取（搜索无命中亦为0并明确提示），1=加载/校验/引用错误（ws-core负责，修源后重读），2=参数错误/精确ID不存在（ws-query负责，纠正输入）或所选核心/页超预算（ws-query负责，用原选择加--full）。模糊匹配多个候选不是成功选中一个。

**本次契约修订及影响。** SR1的根因是容量与字段选择混用，SR2是解除预算时允许重分页，SR3是范围发现遗漏已有description；直接修正C3，不在Agent指引里教绕路。CLI/reports由ws-query实现，ws-doc同步guide/help示例；ws-spine物化查询类型与fixture，存储C1、加载C2、viewer的Model输入及C4不变。未发布的--nodes设计由统一--part nodes替代，不保留别名或兼容分支。强制门槛是字段投影、完整语义和最终输出预算；refs/caveats只是证据与不确定性，不能证明业务正确。实现前检查共享类型/命令组合与本节一致；M1验证长核心不带例子，M2通过实际CLI验证同页重试、分部覆盖和范围发现；跨源编辑不属于稳定页承诺。

### Agent 快捷使用：先知道入口，再只读当前问题需要的概念

以下是待实施的使用流程，不代表当前二进制已经支持vocab。沿用README:56与guide.go的“工作流随CLI发布”机制，不新增外部skill、MCP或自动注入整份词库。

**首次进入项目。** 采用UL的项目在现有Agent指令入口（通常是AGENTS.md）只记录CLI调用路径、地图路径和“领域沟通先查vocab”的短指引，不复制定义；prerelease试点记录隔离二进制的明确路径。Agent首次核对该二进制version和`vocab -h`；不支持时说明版本不符，不退回读取全量JSON。`sysmap guide`前部提供简短UL速查，默认输出即可看到入口；需要格式细节才读spec，普通沟通不要求读完整架构指南。本仓ws-doc提供接入说明，真实项目的指令入口仅在M4获授权后修改。

| Agent当前知道什么 | 最短读取路径（沿用C3，无新接口） | 何时停止 |
| --- | --- | --- |
| 已有完整概念ID | `sysmap vocab sales.cancel_order` | 完整核心已足以回答就停止，不读整个sales目录 |
| 已知范围与用户说法 | `sysmap vocab --find "撤单" --context sales`，再读选中的完整ID | 通常两次领域查询；候选不是定义，不凭候选摘要作答 |
| 不知道业务范围 | `sysmap vocab`查看范围名称与适用说明；范围可判定后限定搜索，否则跨范围`--find` | 不逐个展开所有范围；同名候选先辨析，不静默选第一条 |
| 已在处理某个架构节点 | `sysmap show <node>`取得terms ID，再只读当前问题涉及的条目 | 不因节点绑定多个词就一次展开全部定义；需要关联位置才读`--part nodes`，再用show定位代码 |

**交流时。** 使用该上下文确认的名称，首次必要时显示“取消订单（Cancel order）”；关键排除边界一起表达，例如“取消不代表退款完成”。已收录的中文名称/别名与英文规范名命中同一ID，不保证未收录翻译能命中；英文作答时可解释翻译权威原文，但不得将临时翻译写回为第二份权威定义。

**按需扩大与失败。** 只有候选不足才翻下一页；确需例子或证据时只读该条的`--part examples`或`--part refs`，不会顺带加载其他分部。核心或当前页超预算时，复制错误给出的原命令加--full，仍读取原字段、原页；足够回答就停止，不默认全库、全目录或全图。无命中只说明本次查询未找到，必要时换别名/范围或向用户确认，不推断业务概念不存在。同名仍无法分辨时向用户询问业务含义。发现caveat或用户纠正时明确差异；沟通任务不自行修改词库，有维护授权后只改唯一源并check，修改后重新读取受影响条目。

**实施与验收。** ws-doc在guide.go/README实现入口与速查，ws-query提供已冻结的帮助、候选与完整读取输出；不增加公共契约或写入者。M2在虚构项目中从上述短指引开始，用已有命令实际走通“用户说撤单→限定候选→准确复述定义和排除边界”，检查没有要求读取原始JSON/完整词库；M4再记录真实Agent实际采用的命令与反馈，不能只靠CLI测试声称Agent会遵循指引。

## C4：预发布与隐私

分发所有者是 public `towry/sysmap-cli`，新增 `.github/workflows/prerelease.yml`；既有 release.yml 不改。源码仍在 private `towry/sysmap`；不复制源码到公开commit、日志或Release。只接受 `workflow_dispatch`，不接公共PR触发、无定时任务。

输入 `source_sha`=完整40位SHA、`release_tag`=`v0.3.0-ul.N`（N为正整数）。源码SHA必须已包含在private main；获取后核对HEAD等于输入，在该公开工作流中针对这一checkout运行原有测试/vet并执行源CI的map/viewer检查，成功才构建发布；prerelease.yml 显式使用 actions/setup-node@v4 配置 Node 24，执行 `node --test internal/smap/viewer_test.mjs`。无需扩张只读源码PAT为读取私有Actions的权限。不接受浮动branch/PR ref、不默认偷换为最新main。合并前源码PR仍需原CI成功证据。保留“只发布已合入main”的原有政策，未合并分支预览不在本设计范围。源码功能和分发workflow合并都需要用户批准；本轮不执行。

SYSMAP_RELEASE_TAG仍用于已有stable releaseChanges检查，不能直接填入`-ul.N`使稳定版表校验误失败：预发布测试设置为目标基准`v0.3.0`，ws-doc必须新增该版本的准确变更条目；二进制版本始终为完整预发布tag。二者各有用途，不能把预发布伪装成稳定二进制。

复用GoReleaser snapshot打包配置与四个平台，不另写一套交叉编译器。prerelease workflow把选中源码的.goreleaser.yaml复制到RUNNER_TEMP，在确认无已有snapshot节后追加 `snapshot.version_template: '{{ .Env.SYSMAP_PRERELEASE_VERSION }}'`；环境值为标签去掉v。从source目录以`--config <temp-file> release --snapshot --clean`运行；未来源码已有snapshot节则明确失败并更新此适配，不生成重复YAML键。临时配置不提交、不影响latest工作流。依据：[GoReleaser snapshots](https://goreleaser.com/customization/snapshots/)。实际工具版本记录进manifest，实施时本地/CI构建验证模板版本与version输出精确一致。

无新增secret：GH_DOWNLOAD_PAT只读private源码、persist-credentials:false；公开GITHUB_TOKEN只写public Release。不用gh自动生成私有提交说明。只发布四个既定sysmap归档、checksums.txt、install.sh和release-manifest.json；归档只含sysmap。GoReleaser默认校验和仅涵盖四个归档，发布前将四个归档、install.sh和release-manifest.json汇入单一扁平暂存目录，在该目录以纯文件名（basename）重新生成覆盖全部六个资产的checksums.txt，不含checksum自身且不得带source/或dist/前缀，保持安装器校验兼容。manifest只含release_tag/source_sha/public_workflow_sha/tool versions/目标format与schema，不含私有路径、源码或业务术语。原stable白名单保持六个不变，prerelease增加manifest的白名单独立校验。

public release tag属于**public仓库**，target为workflow使用的public提交，不是private源码SHA；private身份由manifest表达。使用`gh release create ... --prerelease --latest=false --target <public_sha>`；创建前检查tag及release均不存在，同标签构建按concurrency串行；禁止clobber/移动tag/覆盖重发。partial失败后人工检查已有状态，下一次使用新N，不盲重试。可以先draft上传并检查，最终仍显式设置prerelease且latest=false；不要求开启仓库级不可变设置。该方案的不可覆盖是工作流政策，不冒称平台绝对防篡改。

发布后匿名下载、核checksum、运行精确tag二进制确认version，检查Release prerelease=true且latest tag及原assets摘要未变。`install.sh`已有SYSMAP_VERSION与SYSMAP_BIN_DIR，复用它安装到`~/.local/sysmap-prerelease/<tag>/bin`，不改PATH，不覆盖稳定版。GitHub机制依据：[gh release create](https://cli.github.com/manual/gh_release_create)及[Release API](https://docs.github.com/en/rest/releases/releases#create-a-release)。

## Red Cases、成本与可演进边界

| Red Case | 现实依据 | 最终证据与归属 |
| --- | --- | --- |
| RC1：中英同名让Agent选错业务含义 | 用户要求跨语言沟通，两个context允许同名 | 双语同ID、跨context候选不合并、别名歧义不静默选择；ws-query/M1 |
| RC2：尾部例外被预算隐藏 | 现有1000字符cap与用户明确节省上下文 | 长核心原子拒绝+--full完整；分页覆盖末项，混合find不掩盖术语；ws-query/M2 |
| RC3：mount重复定义、坏源让新旧内容混用 | composer前缀及serve last-good真实存在 | 双mount nodes派生、冲突文件失败、坏源整快照；ws-core/ws-view/M2 |
| RC4：术语ref抢走架构代码归属 | CheckTouched最长前缀，check.go annotationOwners | 精确术语引用+目录节点引用下touched仍归属节点；ws-core/M1 |
| RC5：试验包覆盖稳定安装/公开私有文档 | 现有latest/clobber及公开分发 | stable前后摘要一致、隔离安装、资产与归档白名单；ws-dist/M3 |
| RC6：实现正确但人与Agent仍要反复猜词 | 当前没有真实项目效果数据 | 经授权真实项目3个实际沟通任务，用户核对含义；join-pilot/M4 |

增加第二种名称/改显示名只影响源，其他工作不变（unaffected）。输出分页内部性能优化局限reports（locally-adaptable）；改核心字段语义需ws-spine重新冻结并重验core/query/view（reusable-material，不能私自加fallback）。完整翻译是未来新数据契约，不先搭翻译状态机。若真实试点证明业务上下文边界错误，修订源与关联，不因地图层级方便而改变DDD含义。第一个里程碑后测量加载延迟/输出量，再决定是否需要内存优化；本轮不承诺350行实现、固定工期或token节省比例。

## 交付与动作来源

设计文件位置/地图标记/图/临时tasks生命周期来自buildable-plan；图与地图留在repo根，沿用现有system.smap。源/分发仓库边界、无凭据和公开资产限制来自根AGENTS.md与既有迁移决定。精确版本与隔离安装来自install.sh。格式3、UL schema、唯一预发布tag与新workflow是本次可逆设计决定；并非已有能力。文档和地图随实施代码提交，临时tasks及页面不提交；实际合并、手动发布与真实项目写入分别申请对应授权。
