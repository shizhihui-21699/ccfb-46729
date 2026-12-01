# 商品混凝土配合比设计服务（Go）

面向商品混凝土搅拌站的配合比设计 HTTP 服务。技术员输入**强度等级、坍落度、粗骨料最大粒径、
水泥实测 28d 强度**四个参数，服务按 **JGJ 55-2011《普通混凝土配合比设计规程》**
（耐久性最大水胶比引自 **GB 50010-2010（2015 年版）表 3.5.3**）计算每立方米
**水泥、水、砂、石、外加剂**用量，并覆盖三个难点：

1. **水胶比双限值取严**：强度公式（式 5.1.1）算出的 W/B 与环境类别耐久性最大 W/B
   （一类 0.60 / 二a 0.55 / 二b 0.50 / 三a 0.45 / 三b 0.40）取较小者；
   同时执行表 3.0.4 最小胶凝材料用量。
2. **砂率查表二维插值**：表 5.4.2 随「水胶比 × 粗骨料最大粒径」双线性插值
   （区间值可按下限/中值/上限取值），并按 5.4.2 第 3 款做坍落度调整
   （>60mm 每 20mm 砂率 +1 个百分点）。
3. **粉煤灰取代折算**：
   - 掺量法（规程 5.3.2）：`m_f = m_b·β_f`、`m_c = m_b−m_f`，
     强度水胶比按表 5.1.3 粉煤灰影响系数 γf 折减胶材强度（Ⅰ/Ⅱ级取区间上限、Ⅲ级取下限，支持人工指定）；
   - 超量取代法（取代系数折算）：`取代水泥 = C0·β`，`m_f = δ·C0·β`，`m_c = C0·(1−β)`。
4. **工地含水率 → 施工配合比**：用现场报的砂/石含水率把干燥骨料用量换算为湿料称量量，
   并反算现场补加水量（保证总水不变、水胶比不变），可同时输出每盘配料单。

另含：外加剂减水（式 5.2.2）与掺量（式 5.2.3）、质量法（5.5.1）/体积法（5.5.2）
骨料平衡、表 3.0.4 最小胶材、表 3.0.5-1 粉煤灰最大掺量校核、6.2.2 试拌密度校正系数 δ、
完整可审计计算步骤、内置技术员网页与全部查表数据接口。

## 快速开始

```bash
# 运行测试（含规程算例交叉验证）
go test ./...

# 启动 HTTP 服务（默认 :8080，可用 -addr 或 MIX_ADDR 覆盖）
go run ./cmd/mixserver
# 打开 http://localhost:8080/ 即是技术员网页

# 命令行单次计算
go run ./cmd/mixcalc -grade C30 -slump 160 -size 31.5 -fce 48 -env IIa -fa 0.2 \
  -sand-moist 5 -stone-moist 1 -batch 300
go run ./cmd/mixcalc -request examples/c30-pumping-flyash.json -json-out
```

## HTTP API

### `POST /api/v1/design` — 配合比设计

最小请求（其余参数有工程默认值：碎石、钢筋混凝土、一类环境、质量法容重 2400、
默认掺聚羧酸减水剂 减水率 20%/掺量 1.2%、不掺粉煤灰）：

```bash
curl -s http://localhost:8080/api/v1/design \
  -H 'Content-Type: application/json' \
  -d '{"grade":"C30","slump":160,"maxAggregateSize":31.5,"cementStrength":48.0}'
```

完整请求示例见 [`examples/c30-pumping-flyash.json`](examples/c30-pumping-flyash.json)
（C30 泵送 180mm、25mm 碎石、P·O42.5 实测 47MPa、30% Ⅱ级粉煤灰、减水 25%/掺量 2%、
砂 4.5%/石 1.2% 含水、每盘 300kg 水泥）。

主要请求字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `grade` | string | 必填，`"C30"`/`"c30"`/`"30"` |
| `slump` | number | 必填，坍落度 mm（0,300] |
| `maxAggregateSize` | number | 必填，粗骨料最大粒径 mm（表列 10/16/20/31.5/40，支持任意值插值） |
| `cementStrength` | number | 必填，水泥 28d 实测抗压强度 MPa |
| `aggregateType` | string | `crushed`（碎石，默认）/ `pebble`（卵石） |
| `environment` | string | `I`/`IIa`/`IIb`/`IIIa`/`IIIb`（默认 I），也接受「一/二a…」 |
| `maxWaterBinderRatio` | number | 显式耐久限值，覆盖环境表（0.20~0.80） |
| `structuralType` | string | `reinforced`（默认）/ `plain` / `prestressed` |
| `cementType` | string | `ordinary`（P·O，默认）/ `silicate`（P·I/II，影响粉煤灰限量） |
| `method` | string | `mass`（质量法，默认）/ `volume`（体积法） |
| `assumedDensity` | number | 质量法假定拌合物容重 kg/m³，默认 2400（规程允许 2350~2450） |
| `densities` | object | 体积法密度：cement/flyAsh/sand/stone/water/admixture |
| `sandRatioPosition` | number | 砂率区间取值位置 0~1，默认 0.5（中值） |
| `sandRatioOverride` | number | 人工指定最终砂率 %，给出后跳过查表 |
| `sandRatioAdjustment` | number | 砂率附加调整（百分点，人工砂/级配） |
| `sandType` | string | `medium`/`fine`（用水 +5~10）/`coarse`（用水 −5~10） |
| `admixture` | object | `{enabled, name, waterReductionRate(分数), dosageRate(占胶材分数)}`；`enabled:false` 不掺 |
| `flyAsh` | object | `{enabled, grade:I/II/III, mode:ratio/super, ratio}` 或超量法 `{replaceCementRatio, superCoeff}`；`gammaFOverride` 可人工指定 γf |
| `moisture` | object | `{sandPercent, stonePercent}`，百分数（如 5.0 表示 5%） |
| `batchCementKg` | number | 每盘水泥 kg，输出每盘配料单 |
| `measuredDensity` | number | 试拌实测容重，给出后按式 6.2.2 系数 δ 校正全部用量 |

响应核心字段：`targetStrength`、`strengthWaterBinderRatioRaw`、`durabilityMaxWaterBinderRatio`、
`designWaterBinderRatio`、`waterBinderGovernedBy`（`strength`/`durability`）、
`gammaF`、`waterLookup`（查表轨迹）、`binder/cement/flyAsh/water/admixture/sand/stone`、
`sandRatio`（区间/插值/调整轨迹）、`predictedStrength`、`labMix`、`constructionMix`、
`batch`、`densityCorrection`、`warnings`、`steps`（15 步可审计计算过程）。

### 其他接口

- `POST /api/v1/convert-moisture`：传入 `labMix` + `moisture`，只做含水率施工换算。
- `GET /api/v1/tables`：返回服务内置的全部规程表格（σ、αa/αb、环境限值、表 3.0.4、
  γf 区间、表 5.2.1-2 用水量、表 5.4.2 砂率、表 3.0.5-1 粉煤灰限量），页面「规程查表数据」
  区即消费此接口。
- `GET /healthz`：健康检查。
- `GET /`：内置中文技术员网页（零外部依赖，离线可用，手机宽度自适应）。

## 计算流程（与规程条文对应）

1. **配制强度**（4.0.1/表 4.0.2）：C60 以下 `fcu,0 = fcu,k + 1.645σ`
   （≤C20 σ=4.0；C25~C45 σ=5.0；C50~C55 σ=6.0）；C60 及以上 `fcu,0 ≥ 1.15 fcu,k`。
2. **水胶比**（式 5.1.1 + 表 5.1.2）：`W/B = αa·fb /(fcu,0 + αa·αb·fb)`，
   碎石 (0.53, 0.20)、卵石 (0.49, 0.13)；掺粉煤灰时 `fb = γf·fce`（表 5.1.3）。
   与 GB 50010 环境最大 W/B 取 min，工程取两位小数。
3. **用水量**（表 5.2.1-2）：按坍落度档与粒径列线性插值；坍落度 >90mm 以 90mm 档为基础
   每 20mm 加 5 kg/m³（5.2.2）；细/粗砂按注 1 调整；掺外加剂 `m_w = m'_w0·(1−β)`。
4. **胶材**（式 5.3.1）：`m_b = m_w/(W/B)`，并满足表 3.0.4 最小用量
   （C15 及以下按 3.0.4 不执行）；粉煤灰/水泥按 5.3.2/5.3.3 或超量取代法拆分；
   外加剂 `m_a = m_b·β_a`（式 5.2.3）。
5. **砂率**（表 5.4.2 + 5.4.2 条）：W/B 与粒径二维插值取区间值，坍落度 >60mm 加调整。
6. **砂石平衡**：质量法 `m_c+m_f+m_g+m_s+m_a+m_w = m_cp`（默认 2400）；
   或体积法式 5.5.2（密度可配，含气量 α 默认 1%）。
7. **校核与换算**：反算预测强度；含水率换算施工配合比与每盘量；可选密度校正 δ。

## 验证

- `go test ./...`：覆盖配制强度、三张表的精确列点/二维插值、γf 取值、
  经典 C30 教材算例（W/B≈0.58、水 175、砂率 34.9%）、耐久性控制（IIb W/B=0.50）、
  最小胶材抬升、**复现《混凝土》杂志刊载的 JGJ55 C30 泵送粉煤灰完整算例**
  （fcu0=38.2、γf=0.75、W/B=0.45、水≈174.9、B≈388.7、F≈116.6、C≈272、A≈7.8；
  人工砂率 37% 时砂 670/石 1141 与原文一致）、超量取代、含水率闭合、体积法闭合、
  密度校正、全部输入校验，以及 HTTP 接口测试。
- 已用无头 Chrome 对内置页面做真实端到端验证（填表→提交→渲染指标/配合比/施工表/步骤）。

## 部署

```bash
make build      # 产出 ./bin/mixserver
make test       # go test ./...
docker build -t concrete-mix .
docker run -d -p 8080:8080 --name mixdesign concrete-mix
```

服务为纯标准库、无第三方 Go 依赖，`CGO_ENABLED=0` 可静态交叉编译，适合厂区内网部署；
建议前置 nginx 并由站里 MES/地磅系统直接调用 `/api/v1/design` 与
`/api/v1/convert-moisture`。

## 边界与后续可扩展

- 四要素之外的参数均给了工程默认值，正式生产前应按本站原材料实测值
  （水泥强度、砂石表观密度/细度模数、外加剂减水率与掺量、粉煤灰等级）替换；
  规程要求理论配合比必须经第 6 章试配（至少三个水胶比）验证。
- 暂未实现：矿渣粉 γs 双掺（表 5.1.3 数据已核实，可按 γf 同构扩展）、
  干硬性混凝土维勃稠度表 5.2.1-1（坍落度 <10mm 时给出警告）、
  抗冻/高强/大体积等专项表格的自动约束（表 7.2.2-1、表 7.3.2、7.5.3 等，
  可在 `tables.go` 中按现有模式追加）、配合比报告导出（PDF/Excel）。
- 四、五类环境（海洋氯化物、化学侵蚀）的最大水胶比按专门标准/设计文件，
  请用 `maxWaterBinderRatio` 显式传入。

## 参考资料

- [JGJ 55-2011《普通混凝土配合比设计规程》原文 PDF](http://www.hnjsgczljdjc.com/upfile/2025/11/1762332731136.pdf)
- [C30 混凝土配合比计算、强度详解（陕西省交通运输厅转载《混凝土》杂志算例）](https://jtyst.shaanxi.gov.cn/glj/kjxx/201712/t20171206_2661005.html)
