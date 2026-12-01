package mix

import (
	"math"
	"testing"
)

func approx(t *testing.T, got, want, tol float64, msg string) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.4f, want %.4f (tol %.4f)", msg, got, want, tol)
	}
}

func ptr[T any](v T) *T { return &v }

// ---- 配制强度（规程 4.0.1 / 表4.0.2） ----

func TestTargetStrength(t *testing.T) {
	cases := []struct {
		grade int
		want  float64
	}{
		{20, 20 + 1.645*4.0},
		{30, 30 + 1.645*5.0},
		{45, 45 + 1.645*5.0},
		{50, 50 + 1.645*6.0},
		{55, 55 + 1.645*6.0},
		{60, 69.0}, // 1.15×60（式4.0.1-2）
		{80, 92.0},
	}
	for _, c := range cases {
		got, _ := TargetStrength(c.grade)
		approx(t, got, c.want, 1e-6, "TargetStrength")
	}
	if _, err := ParseGrade("C30"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseGrade("c30"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseGrade("30"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseGrade("Cxx"); err == nil {
		t.Fatal("bad grade should fail")
	}
}

// ---- 砂率表二维插值（表5.4.2） ----

func TestSandRatioTableInterpolation(t *testing.T) {
	// 精确列点 + 中值位置
	r := LookupSandRatio(0.40, 40, 40, Crushed, 0.5, 0)
	approx(t, r.RangeLow, 27, 1e-9, "wb0.4 D40 low")
	approx(t, r.RangeHigh, 32, 1e-9, "wb0.4 D40 high")
	approx(t, r.BaseSelected, 29.5, 1e-9, "wb0.4 D40 mid")
	approx(t, r.Selected, 29.5, 1e-9, "no slump adj at 40")

	r = LookupSandRatio(0.70, 40, 16, Crushed, 0.5, 0)
	approx(t, r.BaseSelected, 41.5, 1e-9, "wb0.7 D16 crushed mid")

	r = LookupSandRatio(0.40, 40, 10, Pebble, 0.5, 0)
	approx(t, r.BaseSelected, 29.0, 1e-9, "wb0.4 D10 pebble mid")

	// 非表列粒径 25mm + 水胶比 0.45 双线性插值（陕西算例条件）
	r = LookupSandRatio(0.45, 60, 25, Crushed, 0.5, 0)
	approx(t, r.BaseSelected, 32.6, 0.05, "wb0.45 D25 base")

	// 坍落度调整：180mm → +6 个百分点（5.4.2 第3款）
	if got := SlumpSandAdjustment(31, 180); got != 37 {
		t.Fatalf("slump sand adj: got %.1f want 37", got)
	}
	r = LookupSandRatio(0.45, 180, 25, Crushed, 0.5, 0)
	approx(t, r.SlumpAdjustment, 6.0, 1e-9, "slump180 adj")
	approx(t, r.Selected, 38.6, 0.05, "wb0.45 D25 slump180 final")

	// 区间下限取值位置
	r = LookupSandRatio(0.40, 40, 40, Crushed, 0.0, 0)
	approx(t, r.BaseSelected, 27, 1e-9, "position low")
}

// ---- 用水量查表（表5.2.1-2 + 5.2.2） ----

func TestWaterTableLookup(t *testing.T) {
	// C30 经典条件：坍落度 35~50 档取 40，碎石 40 列 → 175
	w := LookupWater(40, 40, Crushed, SandMedium, nil)
	approx(t, w.TableWater, 175, 1e-9, "water C30 classic")

	// 陕西算例：D=25 在 20/31.5 列间插值，180mm 叠加 +22.5
	w = LookupWater(180, 25, Crushed, SandMedium, nil)
	approx(t, w.BaseAtSize, 210.7, 0.05, "water D25 interpolated")
	approx(t, w.SlumpOverAdjustment, 22.5, 1e-9, "water slump180 extra")
	approx(t, w.TableWater, 233.2, 0.1, "water pre-admix example")

	// 160mm / 31.5 碎石：205 + 17.5
	w = LookupWater(160, 31.5, Crushed, SandMedium, nil)
	approx(t, w.TableWater, 222.5, 0.1, "water slump160 D31.5")

	// 细砂 +7.5
	w = LookupWater(40, 40, Crushed, SandFine, nil)
	approx(t, w.TableWater, 182.5, 1e-9, "fine sand water adj")

	// 卵石列
	w = LookupWater(40, 40, Pebble, SandMedium, nil)
	approx(t, w.TableWater, 160, 1e-9, "pebble D40 band35-50")
}

// ---- γf 粉煤灰系数（表5.1.3，注1 Ⅰ/Ⅱ取上限） ----

func TestGammaF(t *testing.T) {
	g, _, warn := GammaF(0.30, "II", nil)
	approx(t, g, 0.75, 1e-9, "FA 30% grade II upper")
	if warn != "" {
		t.Fatalf("unexpected warn: %s", warn)
	}
	g, _, _ = GammaF(0.20, "II", nil)
	approx(t, g, 0.85, 1e-9, "FA 20% grade II upper")
	g, _, _ = GammaF(0.20, "III", nil)
	approx(t, g, 0.75, 1e-9, "FA 20% grade III lower")
	g, _, _ = GammaF(0.15, "II", nil)
	// 15% 在 10%[0.85,0.95] 与 20%[0.75,0.85] 之间，上限线性插值得 0.90
	approx(t, g, 0.90, 1e-9, "FA 15% grade II interp upper")
	g, _, _ = GammaF(0.25, "II", ptr(0.8))
	approx(t, g, 0.8, 1e-9, "gamma override")
}

// ---- 端到端：经典 C30 无掺合料/无外加剂（教材常见算例） ----

func TestDesignClassicC30(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           40,
		MaxAggSizeMM:      40,
		CementStrengthMPa: 47.5,
		AggregateType:     "crushed",
		Environment:       "I",
		Admixture:         &AdmixtureSpec{Enabled: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 配制强度 38.225
	approx(t, res.TargetStrengthMPa, 38.225, 0.02, "fcu0")
	// 强度水胶比 ≈ 0.582 → 采用 0.58；耐久性一类限值 0.60，强度控制
	approx(t, res.StrengthWBRaw, 0.5819, 0.001, "wb strength raw")
	if res.DesignWB != 0.58 || res.WBGovernedBy != "strength" {
		t.Fatalf("wb design=%v governed=%s", res.DesignWB, res.WBGovernedBy)
	}
	approx(t, res.WaterKgM3, 175, 0.01, "water")
	approx(t, res.CementKgM3, 175/0.58, 0.2, "cement")
	// 最小胶材 280 不控制
	if res.BinderFloorApplied {
		t.Fatal("binder floor should not apply")
	}
	// 砂率 34.9%
	approx(t, res.SandRatioUsed, 34.9, 0.05, "sand ratio")
	// 质量法 2400 平衡
	approx(t, res.LabMix.TotalMass, 2400, 0.5, "total mass")
	approx(t, res.SandKgM3, (2400-175-175/0.58)*0.349, 1.0, "sand mass")
	approx(t, res.StoneKgM3, (2400-175-175/0.58)*0.651, 1.0, "stone mass")
	if res.CementKgM3 < 290 || res.CementKgM3 > 315 {
		t.Fatalf("cement out of textbook range: %.1f", res.CementKgM3)
	}
}

// ---- 耐久性限值取严并控制水胶比（二b 类 0.50） ----

func TestDesignDurabilityGoverns(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           40,
		MaxAggSizeMM:      40,
		CementStrengthMPa: 47.5,
		Environment:       "IIb",
		Admixture:         &AdmixtureSpec{Enabled: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.DesignWB != 0.50 || res.WBGovernedBy != "durability" {
		t.Fatalf("expected durability-controlled wb=0.50, got %.2f (%s)", res.DesignWB, res.WBGovernedBy)
	}
	approx(t, res.CementKgM3, 350, 0.1, "cement at wb0.50")
	approx(t, res.BinderMinKgM3, 320, 0.1, "min binder RC at 0.50")
	approx(t, res.SandRatioUsed, 32.5, 0.05, "sand at wb0.5 D40")
}

// ---- 水胶比双限值 + 最小胶材用量抬升（外加剂减水后） ----

func TestDesignBinderFloorWithAdmixture(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           40,
		MaxAggSizeMM:      40,
		CementStrengthMPa: 47.5,
		Environment:       "I",
		Admixture: &AdmixtureSpec{
			Enabled:            true,
			Name:               "聚羧酸",
			WaterReductionRate: 0.20,
			DosageRate:         0.012,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 表水 175 → 减水后 140；按 0.58 算 B=241.4 < 280 → 最小胶材控制
	approx(t, res.WaterKgM3, 140, 0.01, "reduced water")
	if !res.BinderFloorApplied || res.BinderKgM3 != 280 {
		t.Fatalf("binder floor should apply: B=%.1f applied=%v", res.BinderKgM3, res.BinderFloorApplied)
	}
	approx(t, res.AdmixtureKgM3, 280*0.012, 0.01, "admixture dose on floor binder")
	approx(t, res.ActualWB, 140.0/280.0, 0.001, "actual wb after floor")
}

// ---- 复现陕西省交通厅转载《混凝土》杂志 C30 算例（方案一：30% II级粉煤灰） ----

func TestDesignShaanxiWorkedExample(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           180,
		MaxAggSizeMM:      25,
		CementStrengthMPa: 47,
		AggregateType:     "crushed",
		AssumedDensity:    2380,
		Environment:       "I",
		Admixture: &AdmixtureSpec{
			Enabled:            true,
			Name:               "聚羧酸高性能减水剂",
			WaterReductionRate: 0.25,
			DosageRate:         0.02,
		},
		FlyAsh: &FlyAshSpec{Enabled: true, Grade: "II", Mode: "ratio", Ratio: 0.30},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 原文：fcu0=38.2；γf=0.75；W/B≈0.45；用水 232.5→掺外加剂 174；B=387；F=116；C=271；A=7.7
	approx(t, res.TargetStrengthMPa, 38.2, 0.1, "example fcu0")
	approx(t, res.GammaF, 0.75, 1e-9, "example gammaF")
	if res.DesignWB != 0.45 {
		t.Fatalf("example design wb want 0.45 got %.2f (raw %.4f)", res.DesignWB, res.StrengthWBRaw)
	}
	// 粒径插值我的实现为 210.7（原文手工取 210），故链上用水略高
	if res.WaterKgM3 < 173 || res.WaterKgM3 > 176 {
		t.Fatalf("example water out of range: %.2f", res.WaterKgM3)
	}
	approx(t, res.BinderKgM3, 387, 4, "example binder")
	approx(t, res.FlyAshKgM3, 116, 3, "example fly ash")
	approx(t, res.CementKgM3, 271, 4, "example cement")
	approx(t, res.AdmixtureKgM3, 7.7, 0.4, "example admixture")
	// 引擎自动二维插值+坍落度调整：32.6+6=38.6（原文人工选 31→+6=37）
	approx(t, res.SandRatioUsed, 38.6, 0.1, "example sand ratio auto")

	// 用人工砂率 37% 复现原文砂石量 670/1141
	res2, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           180,
		MaxAggSizeMM:      25,
		CementStrengthMPa: 47,
		AssumedDensity:    2380,
		Admixture:         &AdmixtureSpec{Enabled: true, WaterReductionRate: 0.25, DosageRate: 0.02},
		FlyAsh:            &FlyAshSpec{Enabled: true, Grade: "II", Mode: "ratio", Ratio: 0.30},
		SandRatioOverride: ptr(37.0),
	})
	if err != nil {
		t.Fatal(err)
	}
	approx(t, res2.SandKgM3, 670, 3, "example sand with beta=37")
	approx(t, res2.StoneKgM3, 1141, 4, "example stone with beta=37")
}

// ---- 超量取代系数法 ----

func TestDesignSuperReplacement(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           40,
		MaxAggSizeMM:      31.5,
		CementStrengthMPa: 48,
		Admixture:         &AdmixtureSpec{Enabled: false},
		FlyAsh: &FlyAshSpec{
			Enabled:            true,
			Grade:              "II",
			Mode:               "super",
			ReplaceCementRatio: 0.20,
			SuperCoeff:         1.3,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 基准：W=185（35~50 档 D31.5 碎石），W/B≈0.59 → C0=185/0.59≈313.6
	C0 := 185.0 / 0.59
	wantF := 1.3 * 0.20 * C0
	wantC := 0.80 * C0
	approx(t, res.CementKgM3, wantC, 0.5, "super cement")
	approx(t, res.FlyAshKgM3, wantF, 0.5, "super fly ash F=δβC0")
	approx(t, res.BinderKgM3, wantC+wantF, 0.5, "super binder total")
	if res.FlyAshMode != "super" {
		t.Fatalf("mode = %s", res.FlyAshMode)
	}
	// 粉煤灰占比约 24.5%，未超表3.0.5-1 普通水泥 >0.40 档 30% 限值
	foundMaxWarn := false
	for _, w := range res.Warnings {
		if contains(w, "表3.0.5-1") {
			foundMaxWarn = true
		}
	}
	if foundMaxWarn {
		t.Fatal("should not exceed FA max content")
	}
}

// ---- 含水率换算 ----

func TestMoistureConversion(t *testing.T) {
	lab := MaterialMix{Cement: 300, FlyAsh: 0, Water: 175, Admixture: 0, Sand: 670, Stone: 1250}
	cm := BuildConstruction(lab, &MoistureSpec{SandPercent: 5, StonePercent: 1}, 0)
	approx(t, cm.WetSandKgM3, 703.5, 0.01, "wet sand")
	approx(t, cm.WetStoneKgM3, 1262.5, 0.01, "wet stone")
	approx(t, cm.SandWaterKgM3, 33.5, 0.01, "sand water")
	approx(t, cm.StoneWaterKgM3, 12.5, 0.01, "stone water")
	approx(t, cm.AddedWaterKgM3, 129.0, 0.01, "added water")
	approx(t, cm.TotalWaterKgM3, 175, 0.01, "water closure")
	if len(cm.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", cm.Warnings)
	}
}

func TestMoistureExcessWarning(t *testing.T) {
	lab := MaterialMix{Water: 20, Sand: 1000, Stone: 1000}
	cm := BuildConstruction(lab, &MoistureSpec{SandPercent: 10, StonePercent: 0}, 0)
	if cm.AddedWaterKgM3 >= 0 {
		t.Fatalf("added water should be negative, got %.1f", cm.AddedWaterKgM3)
	}
	if len(cm.Warnings) == 0 {
		t.Fatal("expected over-moisture warning")
	}
}

func TestDesignWithMoistureAndBatch(t *testing.T) {
	res, err := Design(Request{
		Grade:             "C30",
		SlumpMM:           40,
		MaxAggSizeMM:      40,
		CementStrengthMPa: 47.5,
		Admixture:         &AdmixtureSpec{Enabled: false},
		Moisture:          &MoistureSpec{SandPercent: 5, StonePercent: 1},
		BatchCementKg:     300,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ConstructionMix == nil {
		t.Fatal("construction mix missing")
	}
	cm := res.ConstructionMix
	// 水量闭合（容差为展示取整）
	approx(t, cm.TotalWaterKgM3, res.LabMix.Water, 0.2, "construction water closure")
	// 每盘以水泥 300kg 为基准
	if cm.Batch == nil {
		t.Fatal("construction batch missing")
	}
	approx(t, cm.Batch.Cement, 300, 0.2, "batch cement")
	scale := 300 / res.LabMix.Cement
	approx(t, cm.Batch.WetSand, cm.WetSandKgM3*scale, 0.5, "batch wet sand")
	approx(t, res.Batch.Cement, 300, 0.2, "lab batch cement")
}

// ---- 体积法与质量法结果应接近 ----

func TestVolumeMethodClosure(t *testing.T) {
	mass, err := Design(Request{
		Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 47.5,
		Admixture: &AdmixtureSpec{Enabled: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	vol, err := Design(Request{
		Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 47.5,
		Method: "volume", Admixture: &AdmixtureSpec{Enabled: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 体积法绝对体积应≈1
	v := vol.CementKgM3/3100 + vol.FlyAshKgM3/2200 + vol.WaterKgM3/1000 +
		vol.SandKgM3/2650 + vol.StoneKgM3/2700 + 0.01
	approx(t, v, 1.0, 0.01, "volume closure")
	// 两种方法砂石总量差异应在 5% 以内（密度取值接近）
	mAggM := mass.SandKgM3 + mass.StoneKgM3
	mAggV := vol.SandKgM3 + vol.StoneKgM3
	if math.Abs(mAggM-mAggV)/mAggM > 0.05 {
		t.Fatalf("mass agg %.1f vs volume agg %.1f diverge", mAggM, mAggV)
	}
}

// ---- 密度校正（6.2.2） ----

func TestDensityCorrection(t *testing.T) {
	res, err := Design(Request{
		Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 47.5,
		Admixture:           &AdmixtureSpec{Enabled: false},
		MeasuredDensityKgM3: ptr(2380.0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.DensityCorrection == nil || !res.DensityCorrection.Applied {
		t.Fatal("density correction should apply")
	}
	approx(t, res.LabMix.TotalMass, 2380, 0.5, "corrected total density")
	if res.DensityCorrection.Factor <= 0.9 || res.DensityCorrection.Factor >= 1.1 {
		t.Fatalf("correction factor suspicious: %.3f", res.DensityCorrection.Factor)
	}
}

// ---- 输入校验 ----

func TestValidation(t *testing.T) {
	bad := []Request{
		{},
		{Grade: "Cxx", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 48},
		{Grade: "C30", SlumpMM: 0, MaxAggSizeMM: 40, CementStrengthMPa: 48},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 0, CementStrengthMPa: 48},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 0},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 48, Environment: "XX"},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 48,
			FlyAsh: &FlyAshSpec{Enabled: true, Ratio: 0.9}},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 48,
			Admixture: &AdmixtureSpec{Enabled: true, WaterReductionRate: 0.9}},
		{Grade: "C30", SlumpMM: 40, MaxAggSizeMM: 40, CementStrengthMPa: 48,
			MaxWaterBinderRatio: ptr(0.9)},
	}
	for i, req := range bad {
		if _, err := Design(req); err == nil {
			t.Fatalf("case %d expected validation error", i)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
