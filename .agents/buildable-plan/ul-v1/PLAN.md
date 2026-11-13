# UL v1 实施与真实项目试点计划

Status: implemented（M1/M2本机验收通过，源码与独立分发工作流进入PR交付；M3实际发布、M4真实项目试点尚未执行，不代表Agent实际沟通效果已验证）

入口：`system.smap`；行为：`ul-read.mmd`、`ul-prerelease.mmd`；契约：同目录`DESIGN.md`；临时覆盖：`tasks.md`。地图保持当前format2以便现有工具审阅；计划实现的新format3不是提前把自身地图强制迁移。impact 为WIDE：这项能力确实跨共享加载、格式、检查、CLI与渲染，不能靠把术语塞进普通节点假装局部改动；未新增数据库/服务/双向同步。只读邻居serve/tasks/installer不标记为改动，仍纳入集成验证。

## 工作流与写入边界

实施主线程是组合与集成所有者，维护这一份契约；顾问只读，不另开并行写代码的线程。下面是按责任的工作流，不是完整函数清单。

| ID / 地图node | 目标与独占写入 | 依赖 / done_when / 独立验证 | 合流与继续有效条件 |
| --- | --- | --- | --- |
| ws-spine / model | 在model.go物化C1-C3共享类型、Model字段、format3能力判定与契约fixture，含Parse产出的vocab登记位置切片（Path/File/Line）与Node的terms引用ID/行号载体；不写生产stub | 无依赖；类型可编译、虚构正反fixture展示字段/身份/可选性，无假成功加载 | join-contract；语义所有者vocab，唯一契约写入者ws-spine。C1-C3未变则survives；语义变化重冻，fixture可作材料 |
| ws-core / parser, composer, loader, checker, vocab | 对应地图@refs及现有parse/detail/check/file/compose测试；detail.go属parser。vocab.go实现解码/位置校验，Load集成、hash、mount去重、refs隔离；model.go只读 | depends_on join-contract；真实Load成功与失败遵守C1/C2；单测从文件/公共Load/Check观察，不测私有调用顺序 | join-m1；消费冻结Model契约。C2身份/路径/生命周期变化失效，标准库解析与虚构fixture可复用 |
| ws-query / cli, reports, impact | main.go/text.go/impact.go及现有CLI测试；实现vocab查询、分页、json、nodes、find/show/impact/caveats；usage明确vocab的JSON预算例外 | depends_on ws-core；真实CLI按C3原子核心/预算/消歧；通过stdout/stderr/exit验证 | join-m1、join-m2；C1/C3保持则有效；预算数值改变局部适配，选择器/信封语义变则重冻 |
| ws-view / render | render.go/template.html及现有viewer/serve/基线测试；只读serve生产代码；有UL抽屉/搜索/双语/快照标识，复用已有加载 | depends_on join-m1；同一Model→JSON/HTML；无UL字节基线、serve热重载/坏源、浏览器状态检查 | join-m2；C1/C2保持有效。布局变化局部适配；不可私自另建词库读取入口 |
| ws-doc / docs, version | spec.go/guide.go/version.go/README及对应现有测试；声明format3、schema、最低版本/迁移；guide前部提供Agent速查，README说明项目指令只存入口、不复制定义；只读核对main.go usage与C3预算说明一致 | depends_on join-m1；默认guide可见UL入口，已知范围通常两次领域查询准确取得核心；示例在虚构fixture运行，旧格式说明准确；version/review字段不混用 | join-m2；语言措辞可局部修改，命令/版本契约变需重验 |
| ws-dist / distribution | **另一个repo** towry/sysmap-cli的prerelease.yml与最小README说明；本仓ul-prerelease.mmd记录行为，不伪造本地workflow引用；不改stable release.yml | depends_on join-m1；开发/无发布dry-run遵守C4、验证版本与资产；release_gate=join-m2+实际合并与发布授权，不在开发完成时自动发布 | join-release；集成所有者协调两个repo。public/private身份/资产规则不变则有效；平台接口改变局部适配 |

共有约束：一个写入者一次一个工作流；共享测试文件若被其他工作流触及就串行，不靠不同函数名假装无冲突。ws-spine拥有model.go；其他工作流不能追加公共字段。ws-core完成后ws-query才能消费其实现。join-m1后ws-view与ws-doc生产文件互斥、契约已物化，可并行；分发工作流与它们位于不同repo，也可独立开发，但发布门槛不降低。此处不预授权新线程或远端操作。

## 第一里程碑交付可用的最小闭环

### M1：通过真实CLI理解一个中文/英文概念

顺序：ws-spine→join-contract→ws-core→ws-query→join-m1。join-contract是可编译契约与正反fixture检查，不是产品里程碑，不编写返回成功的临时空实现。

M1只实现ws-query中的上下文/术语目录（含范围description）、--find、精确单条core、基本预算错误/仅核心--full及show关联；JSON分页、非core的--part、混合find预算与impact/caveats完整接入留给M2，由同一写入者继续完成，不预建空分支或假成功命令。C1-C3契约提前冻结，不要求M1一次实现全部读取能力。

最小闭环切片是已有command_run的 `cli→loader→vocab→model`，最后`cli→reports`。创建虚构的format3地图、sales上下文和一个关联节点；用户说“撤单”，Agent运行`vocab --find 撤单 --context sales`、读取完整ID，得到中英名称、权威定义及“取消不代表退款完成”的边界，再从show找到绑定节点。实际进程退出码、stdout及源内容作证，不用手写mock输出替代。

在扩大工作前立即否证：同名跨context不可混合，重复JSON键必须定位，双mount不得复制概念，术语ref不能夺走架构代码归属（RC1/RC3/RC4）。长核心必须拒绝半条输出，加--full后保持全部排除项但不带100000 rune示例（SR1）。M1后在同一真实CLI测量小/大虚构输入的读取耗时与输出rune/bytes，不默认加缓存；这些只判断实现瓶颈，不宣称真实沟通收益。若必须复制定义或改变挂载身份才能工作，停止并修订共享契约，不以兼容层掩盖。

### M2：完成可维护、可阅读的预发布候选

ws-query完成全部C3边界，ws-view/ws-doc完成页面与引导；join-m2由主线程验收。行为参照ul-read：正常返回、加载无效、长核心显式展开；serve额外验证上次完整快照+错误提示，修复后hash更新（RC2/RC3）。

按DESIGN的“Agent快捷使用”从虚构项目短入口走通：首次核对版本/帮助，默认guide前1000字符内能看到UL速查；已知范围以候选→单条两次领域查询回答“撤单是否代表已退款”，已有ID只读一次，不需要原始JSON或全部词条。另核未知范围、同名待确认、无命中不等于业务不存在；需要例子/证据才选--part examples/refs，--full只解除原字段/原页预算。M2验证指引与真实命令相符，Agent实际遵循及沟通效果仍由M4真实试点记录。

页面检查default术语、不同语言/缺另一语言名称、长定义、歧义候选、坏源last-good、窄屏；截图必须打开检查。无词库图仍走原基线，模板变更按AGENTS更新tasks_test基线长度/SHA并验证，不能只改预期掩盖无UL回归。

对所有选中需求完成验收矩阵后，在独立分支交付私有源码PR；用户批准合入main后才能发布。map markers不在“测试通过”时提前accept；按项目既有ship流程在相应变更交付后处理。版本v0.3.0-ul.N是否冲突在发布前读取远端tag，不能擅自覆盖。

### M3：发布独立prerelease并完成匿名安装

主线程协调ws-dist与join-release。开始前实际用户批准公共workflow变更/合并和本次发布，不能把本设计请求当发布授权。遵守已有只发布私有main的政策；不为预览分支扩张secret使用面。

1. 私有功能PR CI通过且用户批准合并；记录**精确已合入main的源码SHA**。公共repo独立功能分支PR，检查无private源码/数据，用户批准合并workflow。两仓push时订阅精确head CI，PR订阅评论/审查。
2. ws-dist最小dry-run：从选定源产生临时GoReleaser配置，验证C4版本模板和四平台归档白名单；配置Node 24运行viewer检查，将四归档、安装器和manifest放入扁平暂存目录，以basename重建全部六个资产的校验和并验证安装器兼容；本机/支持平台跑二进制version，其他平台由CI执行原生版本验证或说明未运行边界。无需为设计阶段下载GoReleaser/交叉平台模拟器。
3. 记录发布前`latest` release ID/tag/资产名及摘要。用户批准一次具体source_sha/release_tag后手动dispatch；workflow检查SHA格式/归属main/精确CI、tag/release不存在、HEAD、packaging、checksum、version identity。
4. 按C4建立public tag（target public workflow SHA），draft上传白名单资产，校验后发布`prerelease=true/latest=false`。相同tag串行且禁止覆盖；失败先查状态、改新N，不靠重试clobber。
5. 匿名下载并核checksum，隔离目录精确安装；确认`--version`与manifest同tag。比较稳定二进制摘要、latest身份与资产摘要均不变（RC5）；不改变PATH。记录公开release URL与脱敏证据。

M3完成可让用户在真实项目试点，不等于稳定发布；latest工作流依旧单独受控，M3不会手动dispatch稳定渠道。

### M4：真实项目证明沟通和维护值得采用

这是唯一依赖真实业务资料的检查，不能用虚构单测提前声称通过。发布交接前建立一个**私有跟踪issue**，记录负责人（本任务实施主线程/接手人）、release与source SHA、试点项目授权范围、触发“用户安装该prerelease后”、结果文档位置及完成条件。尚未创建issue；届时获授权后创建，是试点交接硬门槛，不凭空安排定时监控。

用户授权一个真实项目后，主线程先读该项目AGENTS并检查分支/工作区，在独立pilot分支保留原文件路径，记录起始提交；使用该tag的显式绝对二进制路径。让用户与Agent共同确定一个真实业务范围和一小组常用概念，不从代码自动猜业务定义。迁移该地图可达树到format3，加单源和关联，不改业务实现；真实数据只留该私有项目，不复制到本仓examples/tests、公开仓库或公开release。

join-pilot执行3个用户确实会问的任务：中文说法到代码边界、同名跨范围消歧、修改一条定义后重新沟通/页面一致。用户或领域负责人核对用词和排除边界，Agent读目录/候选/所需单条；记录读取命令、输出bytes/rune（不伪称token计数）、误选/遗漏、需要追问次数以及维护改动文件。与同任务原有读法比较时保留相同目标/材料；测量很小，不外推长期token节省。

该步骤验证并移除地图vocab的`unverified: 真实项目读取成本与沟通准确性尚未测量`。成功条件：没有误用其他范围定义、没有遗漏关键例外、不需要复制定义到第二处、修改后所有新视图一致，用户认为输出足够完成三个任务。若不满足，停止推广、在私有issue记录证据；按受影响owner修订，发布新N再测。若用户尚未提供项目/授权，状态是“prerelease已交付，试点待用户”，不能标RC6已通过。

回退：停止显式使用prerelease二进制即回稳定CLI；稳定CLI不得读取format3试点文件。仅撤回本次pilot的地图头部、vocab登记与关联改动，恢复记录的原版本；用户并发改动不回滚，不删除他人文件。试点分支保留作审计/继续调整，不自动删远端分支。真实项目试点证据通过后，另行请求稳定发布，不复用旧批准。

## 最终验证覆盖

| 场景 | 证据入口 | 门槛/负责人 |
| --- | --- | --- |
| 正常读取与多语范围/单条 | go CLI集成测试，虚构map+JSON，逐项核源 | join-m1：中文/英文/别名同ID，无无关完整定义 |
| RC1/2及SR1–SR3 歧义、预算/JSON | 默认/--full/--json、--part各分部、多页及find混合结果；短中文名+超长英文名、转义文本；11页末项超限、同名范围不同description | join-m2：最终编码预算、原子核心不夹带示例、默认/full同页同记录、各分部逐页无重复遗漏、范围说明可见；包括空页及999/1000/1001 rune边界 |
| RC3/4 单源/组合/诊断/所有权 | Load/Check公共接口、重复mount、断链、重复键、越界symlink、计划删除节点 | ws-core：文件行与字段明确、独立child检查、touched归属不变、accept不改源 |
| UI/热更新/旧图兼容 | viewer Node tests、serve真实请求、无UL基线、截图目视 | join-m2：无混合快照、坏源显著提示、修复hash变化 |
| format1/2/3与迁移 | 旧fixture原样运行，未声明根+显式1子图仍通过，旧terms自由详情不变；无system头部的format3子图登记vocab后独立check通过；format3继承format2行为，3混挂旧类失败 | ws-core/ws-doc：有效格式类而非声明全等；旧CLI限制如实说明、reviewed-with不写预发布 |
| RC5 分发/隔离/泄漏 | public Release API、匿名下载校验、tar清单、version/manifest、stable前后摘要 | join-release：无latest变化、无私有源码/文档、不覆盖安装 |
| RC6 沟通与维护价值 | 私有pilot issue与真实任务记录，领域负责人反馈 | join-pilot：三个任务符合业务含义，失败不推广 |

每次代码提交前：`go test -count=1 ./...`、`go vet ./...`；CI的macOS/Linux race、gofmt、build、viewer tests不削弱。实施完成后`sysmap check --refs system.smap`与新增map/JSON检查、`--touched`覆盖实际写面；diagram validate每张图。无真实数据进入fixtures。不要为追求绿灯去掉失败例或修改契约。

## 冻结、合流、适应与交付

C1/C2/C4维持原设计，C3按本轮SR1–SR3修正后重冻：--part选择字段，--full仅解除容量，默认/full共用分页分区，范围目录带完整description。join-contract物化共享类型，生产/消费工作流才开始；原未发布--nodes不保留兼容入口。主线程按join-contract→join-m1→join-m2→join-release→join-pilot取证；只有字段/生命周期改变才重开契约，细节优化留owner内。join证据放实施PR/私有试点issue并在本文追加指针；领域含义由试点领域负责人验收，结构/软件行为由主线程验收，二者不能互相替代。

变化分类：名称调整unaffected；查询效率locally-adaptable；schema字段语义变化reusable-material并重验依赖闭包；按挂载复制概念或复制权威定义的实现invalid。不同源码版本不得覆盖同tag，修复使用新N。未实测性能/交流收益不阻塞设计ready，但阻塞“真实试点通过”和稳定推广的结论。

设计阶段只交付计划；本次实施按buildable-plan将DESIGN/PLAN、地图与图随代码提交，临时tasks/构建页面本地忽略。PR/push遵循用户Git规则；私有main合并、公共workflow合并、手动发布、试点项目写入与稳定发布各需具体授权。目前没有发布release、替换稳定安装或修改真实试点项目。

## 实施验收记录

- M1/M2：真实CLI完成中文别名→完整ID→核心定义/排除边界→关联节点→引用检查；独立测试覆盖默认发现和`SYSMAP_FILE=system.smap`下生成的Next、超限重试及find续读命令实际可执行。
- `go test -count=1 ./...`、`go vet ./...`、`go test -count=1 -race ./...`、23项`viewer_test.mjs`通过；虚构示例与本地图`check --refs`、计划`check --tasks --strict`通过。无UL离线HTML/JSON原有长度与SHA256保持不变，未放宽基线。
- 页面使用本机已有Helium与独立agent-browser会话检查：双语完整核心、歧义不自动选中/不残留旧定义、空结果、仅英文名称、节点往返、窄屏、坏源last-good与恢复。用户已允许替代Playwriter，无浏览器下载。截图存于本地忽略目录，不含真实项目数据。
- 虚构12/3000词条源的同一精确核心输出均为646 rune / 658 bytes；大词库本机读取约37–41ms。此项仅证明输出未随词库正文膨胀，不是token节省或真实Agent行为评测。
- ws-dist在公开分发仓库独立分支新增手动prerelease工作流，stable工作流未修改。真实GoReleaser v2.20.2快照构建四平台通过、归档均仅含sysmap，Darwin arm64二进制精确显示`v0.3.0-ul.1`；工作流输入/边界/资产/校验和的本地fixture与YAML/Bash检查通过。
- 验证边界：本机未执行Linux二进制、hosted Actions、发布后匿名安装及latest前后比较；完整manifest运行被环境保护拦截，未绕过，只有编译/静态及版本提取检查。上述发布验收继续由M3执行，不能据本机打包标记join-release通过。
- 独立只读后端审查发现并复核关闭默认地图参数歧义；规则扫描及主线程自查已执行。专门frontend/Oracle角色工具不可用，未冒充完成相应角色审查。

## 设计检查记录

- `sysmap check system.smap --tasks .agents/buildable-plan/ul-v1/tasks.md --strict --json`：ok=true，16 nodes / 26 edges / 1 flow，diagnostics=[]。
- impact已逐项阅读，13个计划写入node与工作流锚点自动比对一致；WIDE原因与只读邻居见本文开头。唯一未实测caveat由M4/join-pilot覆盖。
- `run-skill-script diagram validate`：ul-read.mmd与ul-prerelease.mmd分别valid=true；`sysmap build ... --tasks ...`成功，审阅副本在`.amp/in/artifacts/ul-plan-map.html`。
- 虚构隔离地图用同一`check --tasks --strict`验证：未知任务归属/缺计划任务时exit1，修正后exit0；临时fixture已删除，未削弱任何gate。
- 本轮`go test -count=1 ./...`、`go vet ./...`、`node --test internal/smap/viewer_test.mjs`通过（19项viewer检查）。只验证现有功能与计划，不代表UL已实现。
- playwriter在本机存在但扩展未连接，未完成浏览器目视检查；没有换工具、安装依赖或启动新服务。页面已生成，视图脚本通过语法检查，保留此限制。
- 同一Zeus顾问独立只读复核确认无架构级阻塞；已补齐解析登记位置载体、无system子图声明位置、地图/usage的JSON预算区分、Node 24及扁平全资产校验和四处对齐，不需再审。main.go仍由ws-query独占，ws-doc只读核对，未制造重叠写入。方法未另经solution-plan-review评分。

## 本轮自行审查：三处缺口及设计修正

本轮按用户要求自行审查，没有再交给顾问。以下保留原反例，避免把设计修正说成产品验证；此前地图/测试通过及顾问结论不能证明CLI读取语义。用户要求继续后就地修正C3，未实施产品代码。

- SR1（高）：C3的--full同时解除核心预算并展开examples/aliases/refs。合法虚构数据中，1459 rune核心的唯一展开入口会返回101498 rune，其中100000 rune是本次不需要的示例。须让完整核心可单独读取，解除预算不隐式扩大字段；由ws-query/ws-doc收口并在M1/M2验证。
- SR2（高）：C3按1000 rune动态分默认页，却未冻结--full重试后的页身份。虚构11条记录中，前10条各自能装一页、两条放不下，第11条超限；允许的--full每页10条实现将其移到第2页，原--page 11 --full返回空页。须保证错误恢复仍定位原记录，例如完整模式保留原分页边界；由ws-query在M2逐页验证，无需数据库或持久游标。
- SR3（中）：C3的contexts JSON投影不含context.description，但范围发现承诺返回用途。同名而适用范围不同的上下文只剩不透明ID，Agent不能仅凭该目录辨明边界。须在范围发现结果提供已有description，不增加手工摘要副本，并验证与真实输出预算一致；由ws-query/ws-doc在M2验证。

**设计修正证据（非产品运行）。** 同一轮Python内存投影实验：带100000 rune示例的虚构术语，仅核心序列化1664 rune，旧式全部展开101739 rune；新核心保留全部排除项且没有examples/aliases/refs正文。11条虚构记录在JSON默认模式有11页，第11页普通读取exit2且stdout空，同页full读取仍返回sales.tail；错误的full重分页只有2页。另以空集、101条短记录、引号/反斜线/换行/中文/emoji、超长项位于首/中/尾构造62次文本/JSON分页读取，验证最多10条、默认≤1000 rune或空拒绝、顺序完整无重复遗漏、full不移动页。两个同名范围的description均保留，JSON共335 rune。实验只证明修订契约存在可行投影，不替代M1/M2真实CLI验收或M4 Agent沟通评测。
