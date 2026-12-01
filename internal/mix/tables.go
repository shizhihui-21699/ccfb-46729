// Package mix 实现商品混凝土配合比设计计算。
//
// 计算流程与查表数据依据：
//   - JGJ 55-2011《普通混凝土配合比设计规程》
//     （配制强度 4.0.1/表4.0.2、水胶比 5.1.1/表5.1.2、
//     粉煤灰影响系数 表5.1.3、用水量 表5.2.1-2 与 5.2.2、
//     外加剂用量 5.2.3、胶材/水泥用量 5.3、砂率 表5.4.2 与 5.4.2 条、
//     质量法/体积法 5.5、最小胶凝材料用量 表3.0.4、
//     矿物掺合料最大掺量 表3.0.5-1、密度校正 6.2.2）
//   - GB 50010-2010（2015 年版）《混凝土结构设计规范》表 3.5.3
//     （环境类别对应的最大水胶比，JGJ 55-2011 第 3.0.3 条引用）
//
// 表中每个单元格均保留规程原值；区间表（砂率、γf）同时给出下限/上限，
// 由调用方按砂率取值位置或粉煤灰等级选取。
package mix

import (
	"fmt"
	"math"
	"strings"
)

// AggregateType 粗骨料品种。
type AggregateType string

const (
	// Crushed 碎石（表中粒径列 16/20/31.5/40）。
	Crushed AggregateType = "crushed"
	// Pebble 卵石（表中粒径列 10/20/31.5/40）。
	Pebble AggregateType = "pebble"
)

// StructuralType 结构类型（决定表 3.0.4 最小胶凝材料用量列）。
type StructuralType string

const (
	Plain       StructuralType = "plain"       // 素混凝土
	Reinforced  StructuralType = "reinforced"  // 钢筋混凝土（商品站最常见）
	Prestressed StructuralType = "prestressed" // 预应力混凝土
)

// SandType 砂的粗细（影响表 5.2.1-2 注 1 的用水量调整）。
type SandType string

const (
	SandMedium SandType = "medium" // 中砂（表值基准）
	SandFine   SandType = "fine"   // 细砂：用水量 +5~10 kg/m3
	SandCoarse SandType = "coarse" // 粗砂：用水量 -5~10 kg/m3
)

// CementType 水泥品种（影响表 3.0.5-1 粉煤灰最大掺量列）。
type CementType string

const (
	CementOrdinary CementType = "ordinary" // 普通硅酸盐水泥 P·O（默认）
	CementSilicate CementType = "silicate" // 硅酸盐水泥 P·I/P·II
)

// ---------------------------------------------------------------------------
// 表 4.0.2 标准差 σ（MPa）
// ---------------------------------------------------------------------------

// sigmaForGrade 按设计强度等级查规程表 4.0.2 的强度标准差。
// 无近期统计资料时使用；C60 及以上走 4.0.1-2 的 1.15 fcu,k 规则，不查 σ。
func sigmaForGrade(gradeNumber int) float64 {
	switch {
	case gradeNumber <= 20:
		return 4.0 // ≤C20
	case gradeNumber <= 45:
		return 5.0 // C25~C45
	default:
		return 6.0 // C50~C55
	}
}

// TargetStrength 计算混凝土配制强度 f_cu,0（规程 4.0.1）。
// 返回配制强度（MPa）与计算依据说明。
func TargetStrength(gradeNumber int) (fcu0 float64, basis string) {
	if gradeNumber >= 60 {
		// 4.0.1-2：设计强度等级不小于 C60 时，f_cu,0 ≥ 1.15 f_cu,k
		return 1.15 * float64(gradeNumber),
			fmt.Sprintf("JGJ55-2011 式(4.0.1-2)：fcu,0 = 1.15 × fcu,k = 1.15×%d = %.1f MPa",
				gradeNumber, 1.15*float64(gradeNumber))
	}
	sigma := sigmaForGrade(gradeNumber)
	fcu0 = float64(gradeNumber) + 1.645*sigma
	return fcu0,
		fmt.Sprintf("JGJ55-2011 式(4.0.1-1)+表4.0.2：σ=%.1f MPa，fcu,0 = %d + 1.645×%.1f = %.2f MPa",
			sigma, gradeNumber, sigma, fcu0)
}

// ---------------------------------------------------------------------------
// 表 5.1.2 回归系数 αa、αb
// ---------------------------------------------------------------------------

type regressionCoeffs struct {
	AlphaA float64
	AlphaB float64
}

var regressionTable = map[AggregateType]regressionCoeffs{
	Crushed: {AlphaA: 0.53, AlphaB: 0.20}, // 碎石
	Pebble:  {AlphaA: 0.49, AlphaB: 0.13}, // 卵石
}

// ---------------------------------------------------------------------------
// GB 50010 表 3.5.3 环境类别 → 最大水胶比（JGJ55 第 3.0.3 条引用）
// ---------------------------------------------------------------------------

// Environment 环境类别耐久性要求。
type Environment struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	MaxWB     float64 `json:"maxWaterBinderRatio"`
	MinGrade  int     `json:"minStrengthGrade"`
	Condition string  `json:"condition"`
}

// Environments 常用一~三b 类环境（GB 50010-2010 表 3.5.3）。
// 四、五类（海洋氯化物、化学侵蚀等）应按专门标准/设计文件取值，
// 可通过请求中的 maxWaterBinderRatio 显式指定。
var Environments = []Environment{
	{Key: "I", Name: "一类", MaxWB: 0.60, MinGrade: 20,
		Condition: "室内干燥环境；永久的无侵蚀性静水浸没环境"},
	{Key: "IIa", Name: "二a类", MaxWB: 0.55, MinGrade: 25,
		Condition: "室内潮湿环境；非严寒寒冷地区露天/与无侵蚀性水土直接接触环境"},
	{Key: "IIb", Name: "二b类", MaxWB: 0.50, MinGrade: 30,
		Condition: "干湿交替、水位频繁变动；严寒寒冷地区露天及冰冻线以上接触环境"},
	{Key: "IIIa", Name: "三a类", MaxWB: 0.45, MinGrade: 35,
		Condition: "严寒寒冷地区冬季水位变动区；受除冰盐影响；海风环境"},
	{Key: "IIIb", Name: "三b类", MaxWB: 0.40, MinGrade: 40,
		Condition: "盐渍土；受除冰盐作用；海岸环境"},
}

var environmentAliases = map[string]string{
	"1": "I", "一类": "I", "i": "I",
	"2a": "IIa", "iia": "IIa", "二a": "IIa", "二a类": "IIa",
	"2b": "IIb", "iib": "IIb", "二b": "IIb", "二b类": "IIb",
	"3a": "IIIa", "iiia": "IIIa", "三a": "IIIa", "三a类": "IIIa",
	"3b": "IIIb", "iiib": "IIIb", "三b": "IIIb", "三b类": "IIIb",
}

// LookupEnvironment 按 key/别名查找环境类别；找不到返回 false。
func LookupEnvironment(key string) (Environment, bool) {
	k := strings.TrimSpace(key)
	if alias, ok := environmentAliases[strings.ToLower(k)]; ok {
		k = alias
	} else if alias, ok := environmentAliases[k]; ok {
		k = alias
	}
	for _, e := range Environments {
		if strings.EqualFold(e.Key, k) {
			return e, true
		}
	}
	return Environment{}, false
}

// ---------------------------------------------------------------------------
// 表 3.0.4 混凝土的最小胶凝材料用量（kg/m3）
//
// 表首列为“最大水胶比”档位：0.60 / 0.55 / 0.50 / ≤0.45；
// 表中空白（—）表示该组合未单列，计算时回落钢筋混凝土列（最常用且不低于
// 结构安全需要），并在结果说明中提示。
// ---------------------------------------------------------------------------

type minBinderRow struct {
	MaxWB       float64 `json:"maxWB"`
	Plain       float64 `json:"plain"`       // 素混凝土
	Reinforced  float64 `json:"reinforced"`  // 钢筋混凝土
	Prestressed float64 `json:"prestressed"` // 预应力混凝土
}

var minBinderTable = []minBinderRow{
	{MaxWB: 0.60, Plain: 250, Reinforced: 280, Prestressed: 300},
	{MaxWB: 0.55, Plain: 280, Reinforced: 300, Prestressed: 300},
	{MaxWB: 0.50, Plain: 0, Reinforced: 320, Prestressed: 0},
	{MaxWB: 0.45, Plain: 0, Reinforced: 330, Prestressed: 0}, // ≤0.45 档
}

// MinBinder 按耐久性最大水胶比与结构类型取最小胶凝材料用量。
// 档位之间线性插值；超出 0.45~0.60 范围按端点取值。
// C15 及以下强度等级按规程 3.0.4 条文不执行本表（返回 0）。
func MinBinder(durabilityMaxWB float64, st StructuralType, gradeNumber int) (kg float64, source string, fallback bool) {
	if gradeNumber <= 15 {
		return 0, "JGJ55 第3.0.4条：C15及其以下强度等级混凝土不执行最小胶凝材料用量表", false
	}
	// 钢筋混凝土列锚点（按最大水胶比升序，与 Interp1D 的升序约定一致）。
	rcX := []float64{0.45, 0.50, 0.55, 0.60}
	rcY := []float64{330, 320, 300, 280}
	rc := Interp1D(rcX, rcY, durabilityMaxWB)

	switch st {
	case Plain:
		// 素混凝土仅 0.60→250、0.55→280 两档有值。
		if durabilityMaxWB >= 0.55 {
			v := Interp1D([]float64{0.55, 0.60}, []float64{280, 250}, durabilityMaxWB)
			return round1(v), "表3.0.4 素混凝土列按 0.55/0.60 档插值", false
		}
		return rc, "表3.0.4 素混凝土列在该水胶比档为空白，回落钢筋混凝土列取值", true
	case Prestressed:
		if durabilityMaxWB >= 0.55 {
			return 300, "表3.0.4 预应力混凝土列（0.55/0.60 档均为 300）", false
		}
		return rc, "表3.0.4 预应力混凝土列在该水胶比档为空白，回落钢筋混凝土列取值", true
	default: // Reinforced
		return round1(rc), "表3.0.4 钢筋混凝土列按最大水胶比档位插值", false
	}
}

// ---------------------------------------------------------------------------
// 表 3.0.5-1 钢筋混凝土中矿物掺合料最大掺量（%）（粉煤灰行）
// ---------------------------------------------------------------------------

// MaxFlyAshRatio 返回粉煤灰最大质量掺量（占胶凝材料）。
// 按水泥品种与水胶比档位查表；返回 0 表示无限制（不会发生）。
func MaxFlyAshRatio(cement CementType, wb float64) float64 {
	// 粉煤灰行：W/B≤0.40 与 >0.40 两档。
	le040 := wb <= 0.40
	switch cement {
	case CementSilicate: // 采用硅酸盐水泥
		if le040 {
			return 0.45
		}
		return 0.40
	default: // 普通硅酸盐水泥
		if le040 {
			return 0.35
		}
		return 0.30
	}
}

// ---------------------------------------------------------------------------
// 表 5.1.3 粉煤灰影响系数 γf（区间值，按掺量%）
//
// 规程注 1：采用Ⅰ级、Ⅱ级粉煤灰宜取上限值；Ⅲ级取下限（工程惯例）。
// 掺量超过 40% 表中无 γf（规程要求经试验确定）。
// ---------------------------------------------------------------------------

type gammaRangeRow struct {
	DosePct float64
	Low     float64
	High    float64
}

var gammaFTable = []gammaRangeRow{
	{DosePct: 0, Low: 1.00, High: 1.00},
	{DosePct: 10, Low: 0.85, High: 0.95},
	{DosePct: 20, Low: 0.75, High: 0.85},
	{DosePct: 30, Low: 0.65, High: 0.75},
	{DosePct: 40, Low: 0.55, High: 0.65},
	// 50% 档 γf 表中为 “—”，超出本表范围。
}

// GammaF 计算粉煤灰影响系数。ratio 为粉煤灰占胶凝材料质量分数（0~1）。
// grade 为 "I"/"II"/"III"；override 非 nil 时直接使用。
// 返回 γf、取值说明、警告（如超表范围）。
func GammaF(ratio float64, grade string, override *float64) (gamma float64, note string, warn string) {
	if override != nil {
		return *override, fmt.Sprintf("人工指定 γf=%.2f", *override), ""
	}
	dose := ratio * 100
	if dose > 40 {
		warn = fmt.Sprintf("粉煤灰掺量 %.0f%% 超出表5.1.3（≤40%%），γf 按 40%% 档就近取值，规程要求经试验确定", dose)
		dose = 40
	}
	low := Interp1D(gammaDoseX(), gammaLowY(), dose)
	high := Interp1D(gammaDoseX(), gammaHighY(), dose)
	g := strings.ToUpper(strings.TrimSpace(grade))
	switch g {
	case "I", "Ⅱ", "II", "1":
		return high, fmt.Sprintf("表5.1.3：掺量 %.0f%% 区间 %.2f~%.2f，Ⅰ级粉煤灰按注1取上限 %.2f", ratio*100, low, high, high), warn
	case "III", "Ⅲ", "3":
		return low, fmt.Sprintf("表5.1.3：掺量 %.0f%% 区间 %.2f~%.2f，Ⅲ级粉煤灰取下限 %.2f", ratio*100, low, high, low), warn
	default: // Ⅱ级（F-II）最常见，按注 1 取上限
		return high, fmt.Sprintf("表5.1.3：掺量 %.0f%% 区间 %.2f~%.2f，Ⅱ级粉煤灰按注1取上限 %.2f", ratio*100, low, high, high), warn
	}
}

func gammaDoseX() []float64 {
	x := make([]float64, len(gammaFTable))
	for i, r := range gammaFTable {
		x[i] = r.DosePct
	}
	return x
}
func gammaLowY() []float64 {
	y := make([]float64, len(gammaFTable))
	for i, r := range gammaFTable {
		y[i] = r.Low
	}
	return y
}
func gammaHighY() []float64 {
	y := make([]float64, len(gammaFTable))
	for i, r := range gammaFTable {
		y[i] = r.High
	}
	return y
}

// ---------------------------------------------------------------------------
// 表 5.2.1-2 塑性混凝土的用水量（kg/m3）
// ---------------------------------------------------------------------------

// WaterBand 一个坍落度档位（mm）及其在各粒径列下的用水量。
type WaterBand struct {
	SlumpMax float64   `json:"slumpMax"` // 该档覆盖到的坍落度上限（10~30 档以 30 为界，依次 50/70/90）
	Pebble   []float64 `json:"pebble"`   // 对应 WaterSizes[Pebble] 列
	Crushed  []float64 `json:"crushed"`  // 对应 WaterSizes[Crushed] 列
}

// WaterSizes 各骨料品种表中粗骨料最大公称粒径列（mm）。
var WaterSizes = map[AggregateType][]float64{
	Pebble:  {10, 20, 31.5, 40},
	Crushed: {16, 20, 31.5, 40},
}

// WaterTable 表 5.2.1-2 原值（行：坍落度档 10~30 / 35~50 / 55~70 / 75~90）。
var WaterTable = []WaterBand{
	{SlumpMax: 30, Pebble: []float64{190, 170, 160, 150}, Crushed: []float64{200, 185, 175, 165}},
	{SlumpMax: 50, Pebble: []float64{200, 180, 170, 160}, Crushed: []float64{210, 195, 185, 175}},
	{SlumpMax: 70, Pebble: []float64{210, 190, 180, 170}, Crushed: []float64{220, 205, 195, 185}},
	{SlumpMax: 90, Pebble: []float64{215, 195, 185, 175}, Crushed: []float64{230, 215, 205, 195}},
}

// WaterLookupResult 用水量查表结果。
type WaterLookupResult struct {
	// BaseAtSize 选定坍落度档内、按最大粒径线性插值后的基准用水量（未做 >90 调整、未做砂型调整）。
	BaseAtSize float64 `json:"baseAtSize"`
	// BandIndex 命中的坍落度档下标。
	BandIndex int `json:"bandIndex"`
	// SlumpOverAdjustment 坍落度 >90mm 时按 5.2.2 的增量（kg/m3）。
	SlumpOverAdjustment float64 `json:"slumpOverAdjustment"`
	// SandAdjustment 砂型（细/粗砂）调整量（kg/m3）。
	SandAdjustment float64 `json:"sandAdjustment"`
	// TableWater 未掺外加剂的推定用水量 m'_w0（含上述调整）。
	TableWater float64  `json:"tableWater"`
	Notes      []string `json:"notes"`
	Warnings   []string `json:"warnings"`
}

// LookupWater 按坍落度、粗骨料最大粒径、骨料品种、砂型查/插值用水量。
// sandAdjustOverride 非 nil 时覆盖砂型调整量（kg/m3，可为负）。
func LookupWater(slump, maxSize float64, agg AggregateType, sand SandType, sandAdjustOverride *float64) WaterLookupResult {
	res := WaterLookupResult{}
	sizes := WaterSizes[agg]

	// 坍落度档位：表中档位区间为 10~30/35~50/55~70/75~90，
	// 现场坍落度通常为 5mm 整倍数，档间空隙按相邻档边界就近归入。
	bandIdx := 0
	switch {
	case slump <= 30:
		bandIdx = 0
	case slump <= 50:
		bandIdx = 1
	case slump <= 70:
		bandIdx = 2
	default:
		bandIdx = 3 // >90 也以 75~90（90mm）档为基础，见 5.2.2
	}
	res.BandIndex = bandIdx
	band := WaterTable[bandIdx]
	values := band.Pebble
	bandName := "10~30"
	if agg == Crushed {
		values = band.Crushed
	}
	switch bandIdx {
	case 1:
		bandName = "35~50"
	case 2:
		bandName = "55~70"
	case 3:
		bandName = "75~90"
	}

	base, clamped := InterpSize(sizes, values, maxSize)
	res.BaseAtSize = round1(base)
	res.Notes = append(res.Notes,
		fmt.Sprintf("表5.2.1-2：坍落度 %s mm 档、%s 最大粒径列 %v，按最大粒径 %.1f mm 线性插值得基准用水量 %.1f kg/m³",
			bandName, aggName(agg), sizes, maxSize, res.BaseAtSize))
	if clamped {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("粗骨料最大粒径 %.1f mm 超出表列范围 %v，用水量按端点列取值", maxSize, sizes))
	}

	// 5.2.2：以 90mm 坍落度用水量为基础，每增大 20mm 增加 5 kg/m3。
	if slump > 90 {
		res.SlumpOverAdjustment = round1(5 * (slump - 90) / 20)
		res.Notes = append(res.Notes,
			fmt.Sprintf("式(5.2.2)补充规则：坍落度 %.0f>90mm，以 90mm 档为基础每增 20mm 加 5kg：+%.1f kg/m³",
				slump, res.SlumpOverAdjustment))
	}
	if slump < 10 {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("坍落度 %.0f mm 小于塑性混凝土表下限 10mm，已按 10~30 档取值；干硬性混凝土应按维勃稠度查 表5.2.1-1", slump))
	}

	// 表 5.2.1-2 注 1：中砂为基准；细砂 +5~10，粗砂 -5~10。取区间中值 7.5，可由参数覆盖。
	if sandAdjustOverride != nil {
		res.SandAdjustment = round1(*sandAdjustOverride)
	} else {
		switch sand {
		case SandFine:
			res.SandAdjustment = 7.5
			res.Notes = append(res.Notes, "表5.2.1-2 注1：采用细砂，用水量增加 5~10 kg/m³，取中值 +7.5")
		case SandCoarse:
			res.SandAdjustment = -7.5
			res.Notes = append(res.Notes, "表5.2.1-2 注1：采用粗砂，用水量减少 5~10 kg/m³，取中值 -7.5")
		default:
			res.SandAdjustment = 0
		}
	}

	res.TableWater = round1(res.BaseAtSize + res.SlumpOverAdjustment + res.SandAdjustment)
	return res
}

// ---------------------------------------------------------------------------
// 表 5.4.2 混凝土的砂率（%，区间值）
//
// 行：水胶比 0.40/0.50/0.60/0.70；列：各品种最大粒径；单元格 [下限, 上限]。
// ---------------------------------------------------------------------------

var sandWBRows = []float64{0.40, 0.50, 0.60, 0.70}

// SandTableData 砂率表一个骨料品种的列与单元格。
type SandTableData struct {
	Sizes []float64      `json:"sizes"` // 粗骨料最大粒径列 mm
	Cells [][][2]float64 `json:"cells"` // [水胶比行][粒径列] = {下限, 上限}
}

// sandTable 结构：[水胶比行][粒径列] = {下限, 上限}
var sandTable = map[AggregateType]SandTableData{
	Crushed: {
		Sizes: []float64{16, 20, 31.5, 40},
		Cells: [][][2]float64{
			{{30, 35}, {29, 34}, {28, 33}, {27, 32}}, // W/B=0.40
			{{33, 38}, {32, 37}, {31, 36}, {30, 35}}, // W/B=0.50
			{{36, 41}, {35, 40}, {34, 39}, {33, 38}}, // W/B=0.60
			{{39, 44}, {38, 43}, {37, 42}, {36, 41}}, // W/B=0.70
		},
	},
	Pebble: {
		Sizes: []float64{10, 20, 31.5, 40},
		Cells: [][][2]float64{
			{{26, 32}, {25, 31}, {24, 30}, {23, 29}}, // W/B=0.40
			{{30, 35}, {29, 34}, {28, 33}, {27, 32}}, // W/B=0.50
			{{33, 38}, {32, 37}, {31, 36}, {30, 35}}, // W/B=0.60
			{{36, 41}, {35, 40}, {34, 39}, {33, 38}}, // W/B=0.70
		},
	},
}

// SandRatioResult 砂率查表插值结果。
type SandRatioResult struct {
	// RangeLow / RangeHigh 插值后表中区间（已含坍落度调整前的表区间）。
	RangeLow  float64 `json:"rangeLow"`
	RangeHigh float64 `json:"rangeHigh"`
	// BaseSelected 按 position（0=下限，0.5=中值，1=上限）在插值区间内选取的砂率。
	BaseSelected float64 `json:"baseSelected"`
	// SlumpAdjustment 坍落度 >60mm 的砂率增量（百分点）。
	SlumpAdjustment float64 `json:"slumpAdjustment"`
	// ExtraAdjustment 人工附加调整（百分点，如砂细度/人工砂）。
	ExtraAdjustment float64 `json:"extraAdjustment"`
	// Selected 最终采用砂率（%）。
	Selected float64  `json:"selected"`
	Notes    []string `json:"notes"`
	Warnings []string `json:"warnings"`
}

// LookupSandRatio 按水胶比、最大粒径二维插值查 表5.4.2，
// 并按 5.4.2 第 3 款做坍落度调整（>60mm 每 20mm 砂率 +1%）。
// position 取 [0,1]；extraAdjust 为规程注 1/2/3 之外的人工微调（百分点）。
func LookupSandRatio(wb, slump, maxSize float64, agg AggregateType, position, extraAdjust float64) SandRatioResult {
	res := SandRatioResult{ExtraAdjustment: extraAdjust}
	if position < 0 {
		position = 0
	}
	if position > 1 {
		position = 1
	}
	tbl := sandTable[agg]

	// 第一步：对每个水胶比行，沿粒径方向插值出该 W/B 下的区间端点。
	lowByWB := make([]float64, len(sandWBRows))
	highByWB := make([]float64, len(sandWBRows))
	sizeClamped := false
	for i := range sandWBRows {
		lows := make([]float64, len(tbl.Sizes))
		highs := make([]float64, len(tbl.Sizes))
		for j := range tbl.Sizes {
			lows[j] = tbl.Cells[i][j][0]
			highs[j] = tbl.Cells[i][j][1]
		}
		l, c1 := InterpSize(tbl.Sizes, lows, maxSize)
		h, c2 := InterpSize(tbl.Sizes, highs, maxSize)
		lowByWB[i] = l
		highByWB[i] = h
		if c1 || c2 {
			sizeClamped = true
		}
	}

	// 第二步：沿水胶比方向插值（表外按端点钳制并提示）。
	wbClamped := wb < sandWBRows[0] || wb > sandWBRows[len(sandWBRows)-1]
	res.RangeLow = round1(Interp1D(sandWBRows, lowByWB, wb))
	res.RangeHigh = round1(Interp1D(sandWBRows, highByWB, wb))
	res.BaseSelected = round1(res.RangeLow + position*(res.RangeHigh-res.RangeLow))

	posDesc := "中值"
	if position <= 0.01 {
		posDesc = "下限"
	} else if position >= 0.99 {
		posDesc = "上限"
	} else if math.Abs(position-0.5) < 0.01 {
		posDesc = "中值"
	} else {
		posDesc = fmt.Sprintf("位置 %.2f", position)
	}
	res.Notes = append(res.Notes,
		fmt.Sprintf("表5.4.2 二维插值：W/B=%.2f、%s最大粒径 %.1fmm → 砂率区间 %.1f~%.1f%%，按%s取 %.1f%%",
			wb, aggName(agg), maxSize, res.RangeLow, res.RangeHigh, posDesc, res.BaseSelected))

	if sizeClamped {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("粗骨料最大粒径 %.1fmm 超出砂率表列 %v，按端点列插值", maxSize, tbl.Sizes))
	}
	if wbClamped {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("水胶比 %.3f 超出砂率表范围 0.40~0.70，按最近档位取值；W/B<0.40 规程要求经试验确定", wb))
	}

	// 5.4.2 第 3 款：坍落度 >60mm，在表值基础上每增大 20mm 砂率增大 1%。
	if slump > 60 {
		res.SlumpAdjustment = round1((slump - 60) / 20) // 百分点
		res.Notes = append(res.Notes,
			fmt.Sprintf("5.4.2 第3款坍落度调整：%.0fmm 较 60mm 每增 20mm 砂率+1%% → +%.1f 个百分点",
				slump, res.SlumpAdjustment))
	} else if slump < 10 {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("坍落度 %.0fmm<10mm，规程 5.4.2 要求砂率经试验确定，本结果仍按表5.4.2给出", slump))
	}

	res.Selected = round1(res.BaseSelected + res.SlumpAdjustment + res.ExtraAdjustment)
	if res.Selected < 20 || res.Selected > 50 {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("最终砂率 %.1f%% 超出常见 20~50%% 范围，请结合级配与试拌确认", res.Selected))
	}
	return res
}

// SlumpSandAdjustment 是 5.4.2 坍落度砂率调整规则的纯函数形式，便于单独校验：
// 表定砂率 basePercent，坍落度 slumpMM（>60 时每 20mm +1 个百分点）。
func SlumpSandAdjustment(basePercent, slumpMM float64) float64 {
	if slumpMM <= 60 {
		return round1(basePercent)
	}
	return round1(basePercent + (slumpMM-60)/20)
}

// ---------------------------------------------------------------------------
// 通用插值工具
// ---------------------------------------------------------------------------

// Interp1D 在有序（升序）x 锚点上对 y 做线性插值；x 超出范围时钳制到端点。
func Interp1D(xs, ys []float64, x float64) float64 {
	if len(xs) == 0 || len(xs) != len(ys) {
		return 0
	}
	if x <= xs[0] {
		return ys[0]
	}
	if x >= xs[len(xs)-1] {
		return ys[len(ys)-1]
	}
	// xs 应为升序；保险起见排序索引（调用方均为有序表，这里不复制排序）。
	for i := 0; i < len(xs)-1; i++ {
		if x >= xs[i] && x <= xs[i+1] {
			t := (x - xs[i]) / (xs[i+1] - xs[i])
			return ys[i] + t*(ys[i+1]-ys[i])
		}
	}
	return ys[len(ys)-1]
}

// InterpSize 按粒径列插值；返回插值结果与是否发生端点钳制。
func InterpSize(sizes, values []float64, x float64) (float64, bool) {
	if x <= sizes[0] {
		return values[0], x < sizes[0]
	}
	if x >= sizes[len(sizes)-1] {
		return values[len(values)-1], x > sizes[len(sizes)-1]
	}
	for i := 0; i < len(sizes)-1; i++ {
		if x >= sizes[i] && x <= sizes[i+1] {
			t := (x - sizes[i]) / (sizes[i+1] - sizes[i])
			return values[i] + t*(values[i+1]-values[i]), false
		}
	}
	return values[len(values)-1], true
}

// round1 保留 1 位小数（工程用量/百分比展示精度）。
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// roundN 保留 n 位小数。
func roundN(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

func aggName(a AggregateType) string {
	if a == Pebble {
		return "卵石"
	}
	return "碎石"
}

// TableCatalog 供 GET /api/v1/tables 返回全部查表数据（数据驱动、可审计）。
func TableCatalog() map[string]any {
	env := make([]Environment, len(Environments))
	copy(env, Environments)
	return map[string]any{
		"standard": "JGJ 55-2011《普通混凝土配合比设计规程》；耐久性最大水胶比引自 GB 50010-2010(2015版) 表3.5.3",
		"sigmaTable": map[string]any{
			"table":   "表4.0.2 标准差σ(MPa)",
			"rows":    []map[string]any{{"grade": "≤C20", "sigma": 4.0}, {"grade": "C25~C45", "sigma": 5.0}, {"grade": "C50~C55", "sigma": 6.0}},
			"c60Plus": "fcu,0 ≥ 1.15 fcu,k（式4.0.1-2）",
		},
		"regressionCoeffs": map[string]any{
			"table": "表5.1.2 回归系数(αa,αb)",
			"rows":  []map[string]any{{"aggregate": "碎石", "alphaA": 0.53, "alphaB": 0.20}, {"aggregate": "卵石", "alphaA": 0.49, "alphaB": 0.13}},
		},
		"environments": env,
		"minBinderTable": map[string]any{
			"table": "表3.0.4 最小胶凝材料用量(kg/m³)",
			"rows":  minBinderTable,
			"note":  "C15及以下不执行本表；表中空白列计算时回落钢筋混凝土列",
		},
		"gammaFlyAsh": map[string]any{
			"table": "表5.1.3 粉煤灰影响系数γf（区间）",
			"rows":  gammaFTable,
			"note":  "Ⅰ/Ⅱ级粉煤灰取上限，Ⅲ级取下限；掺量>40%需试验确定",
		},
		"waterTablePlastic": map[string]any{
			"table":           "表5.2.1-2 塑性混凝土用水量(kg/m³)，中砂基准",
			"sizes":           WaterSizes,
			"bands":           WaterTable,
			"slumpOver90Rule": "以90mm档用水量为基础，坍落度每增大20mm增加5kg/m³（5.2.2）；>180mm增量可减少",
			"sandNote":        "细砂+5~10kg/m³，粗砂-5~10kg/m³（注1）",
		},
		"sandRatioTable": map[string]any{
			"table":     "表5.4.2 混凝土砂率(%)",
			"wbrRows":   sandWBRows,
			"data":      sandTable,
			"slumpRule": "坍落度10~60mm直接查表；>60mm每增大20mm砂率+1%（5.4.2第3款）；<10mm应试验确定",
			"notes":     []string{"中砂基准；细砂/粗砂相应增减", "人工砂砂率可适当增大", "单粒级粗骨料砂率适当增大"},
		},
		"flyAshMaxContent": map[string]any{
			"table": "表3.0.5-1 钢筋混凝土粉煤灰最大掺量(%)",
			"rows": []map[string]any{
				{"cement": "硅酸盐水泥", "wbLE040": 45, "wbGT040": 40},
				{"cement": "普通硅酸盐水泥", "wbLE040": 35, "wbGT040": 30},
			},
		},
	}
}
