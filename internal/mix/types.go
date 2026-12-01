package mix

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Request 配合比设计请求。四个必填输入为强度等级、坍落度、骨料最大粒径、
// 水泥实测 28d 抗压强度；其余均有符合工程惯例的默认值。
type Request struct {
	// 基础四要素（必填）
	Grade             string  `json:"grade"`            // 强度等级，如 "C30" / "30"
	SlumpMM           float64 `json:"slump"`            // 坍落度 mm（塑性混凝土 10~220）
	MaxAggSizeMM      float64 `json:"maxAggregateSize"` // 粗骨料最大公称粒径 mm（10/16/20/25/31.5/40）
	CementStrengthMPa float64 `json:"cementStrength"`   // 水泥 28d 实测抗压强度 f_ce MPa

	// 材料与环境
	AggregateType       string     `json:"aggregateType,omitempty"`       // crushed(默认) | pebble
	CementType          string     `json:"cementType,omitempty"`          // ordinary(默认) | silicate
	StructuralType      string     `json:"structuralType,omitempty"`      // reinforced(默认) | plain | prestressed
	Environment         string     `json:"environment,omitempty"`         // I(默认) | IIa | IIb | IIIa | IIIb
	MaxWaterBinderRatio *float64   `json:"maxWaterBinderRatio,omitempty"` // 显式耐久性最大水胶比，覆盖环境表
	SandType            string     `json:"sandType,omitempty"`            // medium(默认) | fine | coarse
	Densities           *Densities `json:"densities,omitempty"`           // 体积法/密度用材料表观密度

	// 计算方法
	Method            string   `json:"method,omitempty"`              // mass(默认,质量法) | volume(体积法)
	AssumedDensity    float64  `json:"assumedDensity,omitempty"`      // 质量法假定拌合物容重 kg/m3，默认 2400（规程允许 2350~2450）
	AirContentPercent float64  `json:"airContent,omitempty"`          // 体积法含气量 α%，不引气默认 1
	SandRatioPosition *float64 `json:"sandRatioPosition,omitempty"`   // 砂率区间取值位置 0~1，默认 0.5（中值）
	SandRatioOverride *float64 `json:"sandRatioOverride,omitempty"`   // 人工指定最终砂率(%)，给出后跳过查表
	SandRatioAdjust   float64  `json:"sandRatioAdjustment,omitempty"` // 砂率附加调整（百分点，如人工砂/细砂）
	SandWaterAdjustKg *float64 `json:"sandWaterAdjustment,omitempty"` // 覆盖砂型用水量调整 kg/m3

	// 外加剂（默认按聚羧酸高性能减水剂给出推荐用量；enabled=false 则不掺）
	Admixture *AdmixtureSpec `json:"admixture,omitempty"`

	// 粉煤灰（nil 或 enabled=false 表示不掺）
	FlyAsh *FlyAshSpec `json:"flyAsh,omitempty"`

	// 工地含水率换算（百分比，如砂含水 5.0 表示 5%）
	Moisture *MoistureSpec `json:"moisture,omitempty"`

	// 每盘配料：以水泥用量为基准的每盘水泥 kg；>0 时返回每盘用量
	BatchCementKg float64 `json:"batchCementKg,omitempty"`

	// 试拌实测表观密度 kg/m3（规程 6.2.2 校正系数 δ；给出后自动按 δ 校正全部材料用量）
	MeasuredDensityKgM3 *float64 `json:"measuredDensity,omitempty"`
}

// Densities 材料密度（kg/m3），用于体积法与密度校正。
type Densities struct {
	Cement    float64 `json:"cement,omitempty"`    // 默认 3100（规程可取 2900~3100）
	FlyAsh    float64 `json:"flyAsh,omitempty"`    // 默认 2200（F类粉煤灰典型真值密度）
	Sand      float64 `json:"sand,omitempty"`      // 细骨料表观密度，默认 2650
	Stone     float64 `json:"stone,omitempty"`     // 粗骨料表观密度，默认 2700
	Water     float64 `json:"water,omitempty"`     // 默认 1000
	Admixture float64 `json:"admixture,omitempty"` // 外加剂密度，默认 1150
}

// AdmixtureSpec 外加剂参数。
type AdmixtureSpec struct {
	Enabled            bool    `json:"enabled"`
	Name               string  `json:"name,omitempty"`     // 如“聚羧酸高性能减水剂”
	WaterReductionRate float64 `json:"waterReductionRate"` // 减水率 β（分数，0.20=20%）
	DosageRate         float64 `json:"dosageRate"`         // 掺量 β_a（占胶凝材料质量分数，0.012=1.2%）
}

// FlyAshSpec 粉煤灰参数与取代方式。
type FlyAshSpec struct {
	Enabled bool   `json:"enabled"`
	Grade   string `json:"grade,omitempty"` // I | II(默认) | III

	// Mode="ratio"（默认，规程 5.3.2 掺量法 + 表5.1.3 γf 系数）：
	// Ratio 为粉煤灰占胶凝材料质量比 β_f（如 0.20）。
	Mode  string  `json:"mode,omitempty"`
	Ratio float64 `json:"ratio,omitempty"`

	// Mode="super"（超量取代法/取代系数折算）：
	// 先按不掺粉煤灰算出基准水泥 C0；ReplaceCementRatio=β 为取代水泥率；
	// SuperCoeff=δ 为超量取代系数（F = δ·β·C0，C = C0·(1−β)）。
	ReplaceCementRatio float64 `json:"replaceCementRatio,omitempty"`
	SuperCoeff         float64 `json:"superCoeff,omitempty"`

	GammaFOverride *float64 `json:"gammaFOverride,omitempty"` // 人工指定 γf
	Density        float64  `json:"density,omitempty"`        // 粉煤灰密度，默认 2200
}

// MoistureSpec 现场砂石含水率（百分数）。
type MoistureSpec struct {
	SandPercent  float64 `json:"sandPercent"`  // 砂含水率 %，如 5.0
	StonePercent float64 `json:"stonePercent"` // 石含水率 %，如 1.0
}

// NormalizedRequest 归一化后的请求（内部使用）。
type NormalizedRequest struct {
	Raw Request

	GradeNumber      int
	AggType          AggregateType
	CementType       CementType
	StructType       StructuralType
	Environment      Environment
	DurabilityMaxWB  float64
	DurabilitySource string

	Method          string
	AssumedDensity  float64
	AirContent      float64
	Dens            Densities
	SandPos         float64
	SandOverride    *float64
	SandAdjust      float64
	SandWaterAdjust *float64
	SandType        SandType

	Admixture       *AdmixtureSpec // nil 表示不掺
	FlyAsh          *FlyAshSpec    // nil 表示不掺
	Moisture        *MoistureSpec
	BatchCementKg   float64
	MeasuredDensity *float64
}

var gradeRe = regexp.MustCompile(`(?i)^C?\s*(\d{2,3})$`)

// ParseGrade 解析强度等级，支持 "C30"、"c30"、"30"。
func ParseGrade(s string) (int, error) {
	m := gradeRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, fmt.Errorf("强度等级格式无法识别: %q（应为如 C30 的形式）", s)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, fmt.Errorf("强度等级数值无效: %q", s)
	}
	if n < 10 || n > 120 {
		return 0, fmt.Errorf("强度等级 %d 超出支持范围 10~120", n)
	}
	return n, nil
}

// Normalize 填充默认值并做输入校验。
func (r Request) Normalize() (*NormalizedRequest, error) {
	n := &NormalizedRequest{Raw: r}

	// ---- 四要素 ----
	g, err := ParseGrade(r.Grade)
	if err != nil {
		return nil, err
	}
	n.GradeNumber = g
	if r.SlumpMM <= 0 || r.SlumpMM > 300 {
		return nil, fmt.Errorf("坍落度必须在 (0,300] mm 之间，收到 %v", r.SlumpMM)
	}
	if r.MaxAggSizeMM <= 0 || r.MaxAggSizeMM > 200 {
		return nil, fmt.Errorf("骨料最大粒径必须在 (0,200] mm 之间，收到 %v", r.MaxAggSizeMM)
	}
	if r.CementStrengthMPa < 10 || r.CementStrengthMPa > 120 {
		return nil, fmt.Errorf("水泥实测强度必须在 10~120 MPa 之间，收到 %v", r.CementStrengthMPa)
	}

	// ---- 品种/类型默认 ----
	switch strings.ToLower(strings.TrimSpace(r.AggregateType)) {
	case "", "crushed", "碎石", "stone":
		n.AggType = Crushed
	case "pebble", "卵石", "gravel":
		n.AggType = Pebble
	default:
		return nil, fmt.Errorf("骨料品种 aggregateType 只能是 crushed(碎石) 或 pebble(卵石)，收到 %q", r.AggregateType)
	}
	switch strings.ToLower(strings.TrimSpace(r.CementType)) {
	case "", "ordinary", "po", "普通":
		n.CementType = CementOrdinary
	case "silicate", "pi", "pii", "硅酸盐":
		n.CementType = CementSilicate
	default:
		return nil, fmt.Errorf("水泥品种 cementType 只能是 ordinary 或 silicate，收到 %q", r.CementType)
	}
	switch strings.ToLower(strings.TrimSpace(r.StructuralType)) {
	case "", "reinforced", "rc", "钢筋":
		n.StructType = Reinforced
	case "plain", "素":
		n.StructType = Plain
	case "prestressed", "pc", "预应力":
		n.StructType = Prestressed
	default:
		return nil, fmt.Errorf("结构类型 structuralType 只能是 plain/reinforced/prestressed，收到 %q", r.StructuralType)
	}
	switch strings.ToLower(strings.TrimSpace(r.SandType)) {
	case "", "medium", "中砂":
		n.SandType = SandMedium
	case "fine", "细砂":
		n.SandType = SandFine
	case "coarse", "粗砂":
		n.SandType = SandCoarse
	default:
		return nil, fmt.Errorf("砂类型 sandType 只能是 medium/fine/coarse，收到 %q", r.SandType)
	}

	// ---- 耐久性限值 ----
	if r.MaxWaterBinderRatio != nil {
		wb := *r.MaxWaterBinderRatio
		if wb < 0.20 || wb > 0.80 {
			return nil, fmt.Errorf("显式最大水胶比必须在 0.20~0.80 之间，收到 %.3f", wb)
		}
		n.DurabilityMaxWB = wb
		n.DurabilitySource = fmt.Sprintf("请求显式指定最大水胶比 %.2f（未按环境类别查表）", wb)
		n.Environment = Environment{Key: "CUSTOM", Name: "自定义", MaxWB: wb}
	} else {
		key := r.Environment
		if strings.TrimSpace(key) == "" {
			key = "I"
		}
		env, ok := LookupEnvironment(key)
		if !ok {
			return nil, fmt.Errorf("环境类别 environment 只能是 I/IIa/IIb/IIIa/IIIb（或 一/二a/二b/三a/三b），收到 %q", r.Environment)
		}
		n.Environment = env
		n.DurabilityMaxWB = env.MaxWB
		n.DurabilitySource = fmt.Sprintf("GB50010 表3.5.3 %s类环境（%s）→ 最大水胶比 %.2f", env.Key, env.Name, env.MaxWB)
	}

	// ---- 计算方法与密度 ----
	switch strings.ToLower(strings.TrimSpace(r.Method)) {
	case "", "mass", "质量法":
		n.Method = "mass"
	case "volume", "体积法":
		n.Method = "volume"
	default:
		return nil, fmt.Errorf("计算方法 method 只能是 mass(质量法) 或 volume(体积法)，收到 %q", r.Method)
	}
	n.AssumedDensity = r.AssumedDensity
	if n.AssumedDensity == 0 {
		n.AssumedDensity = 2400 // 规程 5.5.1：可取 2350~2450
	}
	if n.AssumedDensity < 2000 || n.AssumedDensity > 2800 {
		return nil, fmt.Errorf("假定拌合物容重应在 2000~2800 kg/m³ 之间，收到 %v", n.AssumedDensity)
	}
	n.AirContent = r.AirContentPercent
	if n.AirContent == 0 {
		n.AirContent = 1 // 5.5.2：不使用引气剂时 α 可取 1
	}
	if n.AirContent < 0 || n.AirContent > 10 {
		return nil, fmt.Errorf("含气量应在 0~10%% 之间，收到 %v", n.AirContent)
	}
	n.Dens = Densities{Cement: 3100, FlyAsh: 2200, Sand: 2650, Stone: 2700, Water: 1000, Admixture: 1150}
	if r.Densities != nil {
		d := *r.Densities
		if d.Cement > 0 {
			n.Dens.Cement = d.Cement
		}
		if d.FlyAsh > 0 {
			n.Dens.FlyAsh = d.FlyAsh
		}
		if d.Sand > 0 {
			n.Dens.Sand = d.Sand
		}
		if d.Stone > 0 {
			n.Dens.Stone = d.Stone
		}
		if d.Water > 0 {
			n.Dens.Water = d.Water
		}
		if d.Admixture > 0 {
			n.Dens.Admixture = d.Admixture
		}
	}

	// ---- 砂率参数 ----
	n.SandPos = 0.5
	if r.SandRatioPosition != nil {
		if *r.SandRatioPosition < 0 || *r.SandRatioPosition > 1 {
			return nil, fmt.Errorf("sandRatioPosition 必须在 0~1 之间，收到 %.2f", *r.SandRatioPosition)
		}
		n.SandPos = *r.SandRatioPosition
	}
	n.SandOverride = r.SandRatioOverride
	if n.SandOverride != nil {
		if *n.SandOverride < 15 || *n.SandOverride > 60 {
			return nil, fmt.Errorf("人工指定砂率应在 15~60%% 之间，收到 %.1f", *n.SandOverride)
		}
	}
	n.SandAdjust = r.SandRatioAdjust
	if n.SandAdjust < -10 || n.SandAdjust > 10 {
		return nil, fmt.Errorf("砂率附加调整应在 -10~+10 个百分点之间，收到 %v", n.SandAdjust)
	}
	n.SandWaterAdjust = r.SandWaterAdjustKg
	if n.SandWaterAdjust != nil && (*n.SandWaterAdjust < -30 || *n.SandWaterAdjust > 30) {
		return nil, fmt.Errorf("砂型用水量调整应在 -30~+30 kg/m³ 之间，收到 %v", *n.SandWaterAdjust)
	}

	// ---- 外加剂：未提供时给站常用默认（聚羧酸，减水 20%，掺量 1.2%）----
	if r.Admixture == nil {
		n.Admixture = &AdmixtureSpec{
			Enabled:            true,
			Name:               "聚羧酸高性能减水剂（默认参数，请按实际产品调整）",
			WaterReductionRate: 0.20,
			DosageRate:         0.012,
		}
	} else if r.Admixture.Enabled {
		a := *r.Admixture
		if a.Name == "" {
			a.Name = "外加剂"
		}
		if a.WaterReductionRate == 0 {
			a.WaterReductionRate = 0.20
		}
		if a.DosageRate == 0 {
			a.DosageRate = 0.012
		}
		if a.WaterReductionRate < 0 || a.WaterReductionRate > 0.60 {
			return nil, fmt.Errorf("外加剂减水率必须在 0~60%% 之间，收到 %.2f", a.WaterReductionRate)
		}
		if a.DosageRate < 0 || a.DosageRate > 0.05 {
			return nil, fmt.Errorf("外加剂掺量（占胶材）必须在 0~5%% 之间，收到 %.3f", a.DosageRate)
		}
		n.Admixture = &a
	} else {
		n.Admixture = nil
	}

	// ---- 粉煤灰 ----
	if r.FlyAsh != nil && r.FlyAsh.Enabled {
		f := *r.FlyAsh
		if f.Grade == "" {
			f.Grade = "II"
		}
		f.Grade = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(f.Grade), "级", ""))
		if f.Grade != "I" && f.Grade != "II" && f.Grade != "III" {
			return nil, fmt.Errorf("粉煤灰等级只能是 I/II/III，收到 %q", r.FlyAsh.Grade)
		}
		if f.Mode == "" {
			f.Mode = "ratio"
		}
		if f.Mode != "ratio" && f.Mode != "super" {
			return nil, fmt.Errorf("粉煤灰模式 mode 只能是 ratio(掺量法) 或 super(超量取代法)，收到 %q", f.Mode)
		}
		if f.Mode == "ratio" {
			if f.Ratio == 0 {
				f.Ratio = 0.20
			}
			if f.Ratio < 0 || f.Ratio > 0.60 {
				return nil, fmt.Errorf("粉煤灰掺量 ratio 必须在 0~60%% 之间，收到 %.2f", f.Ratio)
			}
		} else {
			if f.ReplaceCementRatio == 0 {
				f.ReplaceCementRatio = 0.20
			}
			if f.SuperCoeff == 0 {
				f.SuperCoeff = 1.3
			}
			if f.ReplaceCementRatio < 0 || f.ReplaceCementRatio > 0.60 {
				return nil, fmt.Errorf("取代水泥率 replaceCementRatio 必须在 0~60%% 之间，收到 %.2f", f.ReplaceCementRatio)
			}
			if f.SuperCoeff < 1 || f.SuperCoeff > 3 {
				return nil, fmt.Errorf("超量取代系数 superCoeff 必须在 1~3 之间，收到 %.2f", f.SuperCoeff)
			}
		}
		if f.Density == 0 {
			f.Density = 2200
		}
		if f.Density < 1500 || f.Density > 3500 {
			return nil, fmt.Errorf("粉煤灰密度应在 1500~3500 kg/m³ 之间，收到 %v", f.Density)
		}
		n.FlyAsh = &f
	}

	// ---- 含水率 ----
	if r.Moisture != nil {
		m := *r.Moisture
		if m.SandPercent < 0 || m.SandPercent > 30 || m.StonePercent < 0 || m.StonePercent > 30 {
			return nil, fmt.Errorf("含水率应在 0~30%% 之间（百分数），收到砂 %.2f%% 石 %.2f%%", m.SandPercent, m.StonePercent)
		}
		n.Moisture = &m
	}

	if r.BatchCementKg < 0 {
		return nil, fmt.Errorf("每盘水泥用量不能为负，收到 %v", r.BatchCementKg)
	}
	n.BatchCementKg = r.BatchCementKg
	n.MeasuredDensity = r.MeasuredDensityKgM3
	if n.MeasuredDensity != nil && (*n.MeasuredDensity < 1800 || *n.MeasuredDensity > 2900) {
		return nil, fmt.Errorf("实测拌合物密度应在 1800~2900 kg/m³ 之间，收到 %v", *n.MeasuredDensity)
	}
	return n, nil
}

// Step 是计算过程中的一个可审计步骤。
type Step struct {
	Stage   string `json:"stage"`             // 阶段编号/名称
	Title   string `json:"title"`             // 步骤标题
	Formula string `json:"formula,omitempty"` // 公式
	Detail  string `json:"detail,omitempty"`  // 代入数值与结果
	Value   string `json:"value,omitempty"`   // 本步结论值（短）
}

// MaterialMix 每立方米材料用量（kg）。
type MaterialMix struct {
	Cement    float64 `json:"cement"`    // 水泥 m_c
	FlyAsh    float64 `json:"flyAsh"`    // 粉煤灰 m_f
	Water     float64 `json:"water"`     // 水 m_w（实验室理论加水量，骨料按干燥基准）
	Admixture float64 `json:"admixture"` // 外加剂 m_a
	Sand      float64 `json:"sand"`      // 细骨料（干砂）m_s
	Stone     float64 `json:"stone"`     // 粗骨料（干石）m_g
	TotalMass float64 `json:"totalMass"` // 合计（应≈假定容重/校正后密度）
}

// ConstructionMix 现场施工配合比（含含水率换算）。
type ConstructionMix struct {
	SandMoisturePercent  float64   `json:"sandMoisturePercent"`
	StoneMoisturePercent float64   `json:"stoneMoisturePercent"`
	WetSandKgM3          float64   `json:"wetSand"`    // 湿砂称量量
	WetStoneKgM3         float64   `json:"wetStone"`   // 湿石称量量
	SandWaterKgM3        float64   `json:"sandWater"`  // 砂带入水
	StoneWaterKgM3       float64   `json:"stoneWater"` // 石带入水
	AddedWaterKgM3       float64   `json:"addedWater"` // 现场应补加水量
	TotalWaterKgM3       float64   `json:"totalWater"` // 总水（=实验室用水量，闭合校验）
	CementKgM3           float64   `json:"cement"`
	FlyAshKgM3           float64   `json:"flyAsh"`
	AdmixtureKgM3        float64   `json:"admixture"`
	Warnings             []string  `json:"warnings,omitempty"`
	Batch                *BatchMix `json:"batch,omitempty"`
}

// BatchMix 每盘配料用量。
type BatchMix struct {
	BatchCementKg float64 `json:"batchCementKg"`
	Scale         float64 `json:"scale"` // 相对每 m³ 的放大系数（以水泥为基准）
	Cement        float64 `json:"cement"`
	FlyAsh        float64 `json:"flyAsh"`
	Water         float64 `json:"water"`
	Admixture     float64 `json:"admixture"`
	Sand          float64 `json:"sand"`
	Stone         float64 `json:"stone"`
	WetSand       float64 `json:"wetSand,omitempty"`
	WetStone      float64 `json:"wetStone,omitempty"`
	AddedWater    float64 `json:"addedWater,omitempty"`
}

// DensityCorrection 试拌密度校正（规程 6.2.2）。
type DensityCorrection struct {
	CalculatedDensity float64 `json:"calculatedDensity"`
	MeasuredDensity   float64 `json:"measuredDensity"`
	Factor            float64 `json:"correctionFactor"` // δ = ρ_ct / ρ_c,c
	Applied           bool    `json:"applied"`
}

// Result 配合比设计完整结果。
type Result struct {
	// 输入回显（归一化后的关键参数）
	Grade             string  `json:"grade"`
	GradeNumber       int     `json:"gradeNumber"`
	SlumpMM           float64 `json:"slump"`
	MaxAggSizeMM      float64 `json:"maxAggregateSize"`
	CementStrengthMPa float64 `json:"cementStrength"`
	AggregateType     string  `json:"aggregateType"`
	StructuralType    string  `json:"structuralType"`
	EnvironmentKey    string  `json:"environment"`
	Method            string  `json:"method"`

	// 强度与水胶比
	TargetStrengthMPa   float64 `json:"targetStrength"`
	TargetStrengthBasis string  `json:"targetStrengthBasis"`
	SigmaMPa            float64 `json:"sigma"`
	AlphaA              float64 `json:"alphaA"`
	AlphaB              float64 `json:"alphaB"`
	GammaF              float64 `json:"gammaF,omitempty"`
	BinderStrengthMPa   float64 `json:"binderStrength,omitempty"`
	StrengthWBRaw       float64 `json:"strengthWaterBinderRatioRaw"` // 公式直算未取整
	DurabilityMaxWB     float64 `json:"durabilityMaxWaterBinderRatio"`
	DurabilitySource    string  `json:"durabilitySource"`
	DesignWB            float64 `json:"designWaterBinderRatio"` // 取严并取两位小数后的采用值
	WBGovernedBy        string  `json:"waterBinderGovernedBy"`  // strength | durability
	ActualWB            float64 `json:"actualWaterBinderRatio"` // 最小胶材用量提高后实际 W/B

	// 用水与外加剂
	WaterLookup        WaterLookupResult `json:"waterLookup"`
	WaterReductionRate float64           `json:"waterReductionRate,omitempty"`
	WaterKgM3          float64           `json:"water"`
	AdmixtureName      string            `json:"admixtureName,omitempty"`
	AdmixtureDosage    float64           `json:"admixtureDosageRate,omitempty"`
	AdmixtureKgM3      float64           `json:"admixture"`

	// 胶材组分
	BinderKgM3         float64 `json:"binder"`
	BinderMinKgM3      float64 `json:"binderMin"`
	BinderMinSource    string  `json:"binderMinSource,omitempty"`
	BinderFloorApplied bool    `json:"binderFloorApplied"`
	CementKgM3         float64 `json:"cement"`
	FlyAshKgM3         float64 `json:"flyAsh"`
	FlyAshMode         string  `json:"flyAshMode,omitempty"`
	FlyAshRatioActual  float64 `json:"flyAshRatioActual,omitempty"`

	// 砂率与骨料
	SandRatio        SandRatioResult `json:"sandRatio"`
	SandRatioUsed    float64         `json:"sandRatioUsed"`
	SandOverrideUsed bool            `json:"sandRatioOverrideUsed"`
	SandKgM3         float64         `json:"sand"`
	StoneKgM3        float64         `json:"stone"`

	// 强度校核
	PredictedStrengthMPa float64 `json:"predictedStrength"`
	StrengthCheckOK      bool    `json:"strengthCheckOk"`

	// 配合比
	LabMix            MaterialMix        `json:"labMix"`
	ConstructionMix   *ConstructionMix   `json:"constructionMix,omitempty"`
	Batch             *BatchMix          `json:"batch,omitempty"`
	DensityCorrection *DensityCorrection `json:"densityCorrection,omitempty"`

	Warnings []string `json:"warnings"`
	Steps    []Step   `json:"steps"`

	// StandardRefs 计算依据条文。
	StandardRefs []string `json:"standardRefs"`
}
