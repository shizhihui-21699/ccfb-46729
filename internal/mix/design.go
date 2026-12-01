package mix

import (
	"fmt"
)

// Design 执行完整配合比设计，返回每立方米理论配合比、（可选）施工配合比与
// 全流程计算步骤。四个必填输入见 Request。
func Design(req Request) (*Result, error) {
	n, err := req.Normalize()
	if err != nil {
		return nil, err
	}

	r := &Result{
		Grade:             n.Raw.Grade,
		GradeNumber:       n.GradeNumber,
		SlumpMM:           n.Raw.SlumpMM,
		MaxAggSizeMM:      n.Raw.MaxAggSizeMM,
		CementStrengthMPa: n.Raw.CementStrengthMPa,
		AggregateType:     string(n.AggType),
		StructuralType:    string(n.StructType),
		EnvironmentKey:    n.Environment.Key,
		Method:            n.Method,
		Warnings:          []string{},
		Steps:             []Step{},
		StandardRefs: []string{
			"JGJ 55-2011《普通混凝土配合比设计规程》",
			"GB 50010-2010(2015年版)《混凝土结构设计规范》表3.5.3（环境最大水胶比，JGJ55 第3.0.3条引用）",
			"GB/T 17671 水泥胶砂强度检验方法(ISO法)",
		},
	}

	addStep(r, "1 配制强度", "计算混凝土配制强度 f_cu,0",
		"f_cu,0 ≥ f_cu,k + 1.645σ ；C60 及以上 f_cu,0 ≥ 1.15 f_cu,k",
		"设计强度等级 C%d（f_cu,k=%d MPa）；%s", n.GradeNumber, n.GradeNumber, TargetStrengthBasis(n))
	fcu0, basis := TargetStrength(n.GradeNumber)
	r.TargetStrengthMPa = roundN(fcu0, 2)
	r.TargetStrengthBasis = basis
	if n.GradeNumber < 60 {
		r.SigmaMPa = sigmaForGrade(n.GradeNumber)
	}

	// ------------------------------------------------------------------
	// 2. 水胶比：强度公式 + 耐久性限值，取较严（较小）者
	// ------------------------------------------------------------------
	coef := regressionTable[n.AggType]
	r.AlphaA, r.AlphaB = coef.AlphaA, coef.AlphaB

	// 粉煤灰对胶材强度的影响系数（掺量法在强度水胶比计算中即计入 γf）。
	gammaF := 1.0
	fb := n.Raw.CementStrengthMPa
	if n.FlyAsh != nil && n.FlyAsh.Mode == "ratio" {
		g, note, w := GammaF(n.FlyAsh.Ratio, n.FlyAsh.Grade, n.FlyAsh.GammaFOverride)
		gammaF = g
		r.GammaF = g
		if w != "" {
			r.Warnings = append(r.Warnings, w)
		}
		r.Steps = append(r.Steps, Step{
			Stage: "2 水胶比", Title: "粉煤灰影响系数 γf（表5.1.3）",
			Formula: "f_b = γ_f · f_ce",
			Detail:  fmt.Sprintf("%s；f_b = %.1f × %.1f = %.2f MPa", note, g, n.Raw.CementStrengthMPa, g*n.Raw.CementStrengthMPa),
		})
		fb = n.Raw.CementStrengthMPa * g
		r.BinderStrengthMPa = roundN(fb, 2)
	}

	wbStrength := coef.AlphaA * fb / (fcu0 + coef.AlphaA*coef.AlphaB*fb)
	r.StrengthWBRaw = roundN(wbStrength, 4)
	r.Steps = append(r.Steps, Step{
		Stage: "2 水胶比", Title: "按强度公式计算水胶比（式5.1.1）",
		Formula: "W/B = αa·f_b / (f_cu,0 + αa·αb·f_b)",
		Detail: fmt.Sprintf("粗骨料=%s：αa=%.2f, αb=%.2f；f_b=%.2f MPa；"+
			"W/B = %.2f×%.2f / (%.2f + %.2f×%.2f×%.2f) = %.4f",
			aggName(n.AggType), coef.AlphaA, coef.AlphaB, fb,
			coef.AlphaA, fb, fcu0, coef.AlphaA, coef.AlphaB, fb, wbStrength),
		Value: fmt.Sprintf("强度要求 W/B ≤ %.3f", wbStrength),
	})

	durMax := n.DurabilityMaxWB
	r.DurabilityMaxWB = durMax
	r.DurabilitySource = n.DurabilitySource
	governed := "strength"
	wbLimit := wbStrength
	if durMax < wbStrength {
		wbLimit = durMax
		governed = "durability"
	}
	r.WBGovernedBy = governed
	wbDesign := roundN(wbLimit, 2) // 工程上水胶比取两位小数
	r.DesignWB = wbDesign

	governingText := "强度公式控制"
	if governed == "durability" {
		governingText = fmt.Sprintf("耐久性限值 %.2f 严于强度要求 %.3f，耐久性控制", durMax, wbStrength)
	} else {
		governingText = fmt.Sprintf("强度要求 %.3f 严于耐久性限值 %.2f，强度控制", wbStrength, durMax)
	}
	r.Steps = append(r.Steps, Step{
		Stage: "2 水胶比", Title: "强度与耐久性双限值取较严者",
		Formula: "W/B_采用 = min(W/B_强度, W/B_耐久)",
		Detail:  fmt.Sprintf("%s；计算限值 %.4f，工程取两位小数 W/B=%.2f", governingText, wbLimit, wbDesign),
		Value:   fmt.Sprintf("W/B = %.2f", wbDesign),
	})

	// ------------------------------------------------------------------
	// 3. 用水量：表5.2.1-2 查表/粒径插值 + >90mm 规则 + 砂型调整
	//    掺外加剂后 m_w0 = m'_w0·(1−β)（式5.2.2）
	// ------------------------------------------------------------------
	wl := LookupWater(n.Raw.SlumpMM, n.Raw.MaxAggSizeMM, n.AggType, n.SandType, n.SandWaterAdjust)
	r.WaterLookup = wl
	r.Warnings = append(r.Warnings, wl.Warnings...)
	for _, note := range wl.Notes {
		r.Steps = append(r.Steps, Step{Stage: "3 用水量", Title: "查表确定未掺外加剂用水量 m'_w0", Detail: note})
	}

	wPrime := wl.TableWater
	w := wPrime
	if n.Admixture != nil {
		eta := n.Admixture.WaterReductionRate
		r.WaterReductionRate = eta
		r.AdmixtureName = n.Admixture.Name
		r.AdmixtureDosage = n.Admixture.DosageRate
		w = wPrime * (1 - eta)
		r.Steps = append(r.Steps, Step{
			Stage: "3 用水量", Title: "外加剂减水（式5.2.2）",
			Formula: "m_w0 = m'_w0 × (1 − β)",
			Detail:  fmt.Sprintf("%s，减水率 β=%.0f%%：m_w0 = %.1f×(1−%.2f) = %.2f kg/m³", n.Admixture.Name, eta*100, wPrime, eta, w),
			Value:   fmt.Sprintf("用水量 %.1f kg/m³", w),
		})
	} else {
		r.Steps = append(r.Steps, Step{
			Stage: "3 用水量", Title: "不掺外加剂",
			Detail: fmt.Sprintf("m_w0 = m'_w0 = %.1f kg/m³", w),
			Value:  fmt.Sprintf("用水量 %.1f kg/m³", w),
		})
	}
	r.WaterKgM3 = w

	// ------------------------------------------------------------------
	// 4. 胶凝材料用量 m_b0 = m_w0 /(W/B)（式5.3.1），并满足表3.0.4 最小值
	// ------------------------------------------------------------------
	binderCalc := w / wbDesign
	bMin, bMinSrc, fbFallback := MinBinder(durMax, n.StructType, n.GradeNumber)
	r.BinderMinKgM3 = bMin
	r.BinderMinSource = bMinSrc
	if fbFallback {
		r.Warnings = append(r.Warnings, "表3.0.4 中该结构类型/水胶比档位为空白，最小胶材用量按钢筋混凝土列取值，请按设计文件确认")
	}
	B := binderCalc
	floorApplied := false
	if bMin > 0 && B < bMin {
		B = bMin
		floorApplied = true
		r.Warnings = append(r.Warnings,
			fmt.Sprintf("按水胶比算得胶材 %.1f kg/m³ 低于表3.0.4 最小用量 %.0f kg/m³，已按最小值取用（实际水胶比降至 %.3f，偏安全）",
				binderCalc, bMin, w/B))
	}
	r.BinderKgM3 = B
	r.BinderFloorApplied = floorApplied
	r.Steps = append(r.Steps, Step{
		Stage: "4 胶凝材料", Title: "胶凝材料用量（式5.3.1）+ 表3.0.4 最小限值",
		Formula: "m_b0 = m_w0 / (W/B)；m_b0 ≥ m_b,min",
		Detail: fmt.Sprintf("m_b0 = %.2f / %.2f = %.1f kg/m³；%s；采用 m_b = %.1f kg/m³%s",
			w, wbDesign, binderCalc, bMinSrc, B, map[bool]string{true: "（最小值控制）", false: ""}[floorApplied]),
		Value: fmt.Sprintf("胶材 %.1f kg/m³", B),
	})

	// ------------------------------------------------------------------
	// 5. 粉煤灰折算（掺量法 / 超量取代系数法）与外加剂用量（式5.2.3）
	// ------------------------------------------------------------------
	admDosage := 0.0
	if n.Admixture != nil {
		admDosage = n.Admixture.DosageRate
	}
	A := B * admDosage

	var C, F float64
	if n.FlyAsh == nil {
		C, F = B, 0
		r.FlyAshMode = "none"
		r.Steps = append(r.Steps, Step{
			Stage: "5 胶材组分", Title: "不掺矿物掺合料",
			Detail: fmt.Sprintf("水泥 m_c = m_b = %.1f kg/m³", C),
		})
	} else {
		f := n.FlyAsh
		if f.Mode == "ratio" {
			// 规程 5.3.2/5.3.3：m_f0 = m_b0·β_f；m_c0 = m_b0 − m_f0
			r.FlyAshMode = "ratio"
			F = B * f.Ratio
			C = B - F
			r.FlyAshRatioActual = f.Ratio
			r.Steps = append(r.Steps, Step{
				Stage: "5 胶材组分", Title: "粉煤灰按掺量折算（式5.3.2/5.3.3，取代系数=掺量）",
				Formula: "m_f = m_b·β_f；m_c = m_b − m_f",
				Detail: fmt.Sprintf("粉煤灰(%s级)掺量 β_f=%.0f%%：m_f = %.1f×%.2f = %.1f；水泥 m_c = %.1f−%.1f = %.1f kg/m³",
					f.Grade, f.Ratio*100, B, f.Ratio, F, B, F, C),
			})
			checkFlyAshMax(r, n.CementType, wbDesign, f.Ratio)
		} else {
			// 超量取代法：基准水泥 C0 中以 β 取代，粉煤灰按超量系数 δ 折算。
			r.FlyAshMode = "super"
			C0 := binderCalc // 不掺粉煤灰的基准水泥用量（按采用 W/B 与用水量）
			beta, delta := f.ReplaceCementRatio, f.SuperCoeff
			replaced := C0 * beta
			F0 := delta * replaced
			Crem := C0 - replaced
			Bsuper := Crem + F0
			scale := 1.0
			if bMin > 0 && Bsuper < bMin {
				scale = bMin / Bsuper
				Bsuper = bMin
			}
			C, F = Crem*scale, F0*scale
			B = C + F
			A = B * admDosage // 胶材总量变化后重算外加剂
			r.BinderKgM3 = B
			r.CementKgM3 = C
			r.FlyAshKgM3 = F
			r.FlyAshRatioActual = F / B
			r.Steps = append(r.Steps, Step{
				Stage: "5 胶材组分", Title: "粉煤灰按超量取代系数折算",
				Formula: "取代水泥 = C0·β；m_f = δ·C0·β；m_c = C0·(1−β)",
				Detail: fmt.Sprintf("基准水泥 C0=%.1f；取代率 β=%.0f%% → 取代 %.1f kg；超量系数 δ=%.2f → 粉煤灰 F=%.1f kg；"+
					"水泥 C=%.1f kg；胶材合计 B=%.1f kg（粉煤灰占比 %.1f%%）%s",
					C0, beta*100, replaced, delta, F, C, B, F/B*100,
					map[bool]string{true: "；低于最小胶材用量，整体等比放大至最小值", false: ""}[scale != 1]),
			})
			checkFlyAshMax(r, n.CementType, wbDesign, F/B)

			// 超量法下用实际粉煤灰占比反查 γf 做强度校核
			gEff, gNote, gWarn := GammaF(F/B, f.Grade, f.GammaFOverride)
			r.GammaF = gEff
			if gWarn != "" {
				r.Warnings = append(r.Warnings, gWarn)
			}
			fb = n.Raw.CementStrengthMPa * gEff
			r.BinderStrengthMPa = roundN(fb, 2)
			r.Steps = append(r.Steps, Step{
				Stage: "2 水胶比", Title: "超量取代体系强度等效校核系数",
				Detail: gNote + fmt.Sprintf("；等效 f_b=%.2f MPa", fb),
			})
		}
	}

	r.CementKgM3 = C
	r.FlyAshKgM3 = F
	r.AdmixtureKgM3 = A
	if n.Admixture != nil {
		r.Steps = append(r.Steps, Step{
			Stage: "5 胶材组分", Title: "外加剂用量（式5.2.3）",
			Formula: "m_a0 = m_b0 · β_a",
			Detail: fmt.Sprintf("%s，掺量 β_a=%.2f%%（占胶材 %.1f kg）：m_a = %.1f×%.4f = %.2f kg/m³",
				n.Admixture.Name, admDosage*100, B, B, admDosage, A),
			Value: fmt.Sprintf("外加剂 %.2f kg/m³", A),
		})
	}

	// ------------------------------------------------------------------
	// 6. 砂率：表5.4.2 随 W/B 与最大粒径二维插值 + 坍落度调整
	// ------------------------------------------------------------------
	var sr SandRatioResult
	if n.SandOverride != nil {
		sr = LookupSandRatio(wbDesign, n.Raw.SlumpMM, n.Raw.MaxAggSizeMM, n.AggType, n.SandPos, n.SandAdjust)
		sr.Selected = *n.SandOverride
		r.SandOverrideUsed = true
		r.Steps = append(r.Steps, Step{
			Stage: "6 砂率", Title: "人工指定砂率",
			Detail: fmt.Sprintf("查表参考区间 %.1f~%.1f%%（插值基准 %.1f%%）；采用人工指定最终砂率 %.1f%%",
				sr.RangeLow, sr.RangeHigh, sr.BaseSelected, *n.SandOverride),
			Value: fmt.Sprintf("砂率 %.1f%%", *n.SandOverride),
		})
	} else {
		sr = LookupSandRatio(wbDesign, n.Raw.SlumpMM, n.Raw.MaxAggSizeMM, n.AggType, n.SandPos, n.SandAdjust)
		for _, note := range sr.Notes {
			r.Steps = append(r.Steps, Step{Stage: "6 砂率", Title: "查表插值确定砂率（表5.4.2）", Detail: note})
		}
		r.Warnings = append(r.Warnings, sr.Warnings...)
		r.Steps = append(r.Steps, Step{
			Stage: "6 砂率", Title: "采用砂率",
			Detail: fmt.Sprintf("表内选取 %.1f%% + 坍落度调整 %.1f + 附加调整 %.1f = %.1f%%",
				sr.BaseSelected, sr.SlumpAdjustment, sr.ExtraAdjustment, sr.Selected),
			Value: fmt.Sprintf("砂率 β_s = %.1f%%", sr.Selected),
		})
	}
	r.SandRatio = sr
	r.SandRatioUsed = sr.Selected

	// ------------------------------------------------------------------
	// 7. 砂、石用量：质量法（5.5.1）或体积法（5.5.2）
	// ------------------------------------------------------------------
	betaS := sr.Selected / 100
	var S, G float64
	if n.Method == "volume" {
		// 5.5.2：m_c/ρ_c + m_f/ρ_f + m_g/ρ_g + m_s/ρ_s + m_w/ρ_w + 0.01α = 1
		airVol := 0.01 * n.AirContent
		occupied := C/n.Dens.Cement + F/n.Dens.FlyAsh + w/n.Dens.Water + airVol
		remaining := 1 - occupied
		if remaining <= 0 {
			return nil, fmt.Errorf("体积法平衡失败：水泥+粉煤灰+水+含气量已占 %.3f m³（≥1），请核对密度/用量", occupied)
		}
		k := betaS/n.Dens.Sand + (1-betaS)/n.Dens.Stone
		mAgg := remaining / k
		S = mAgg * betaS
		G = mAgg * (1 - betaS)
		r.Steps = append(r.Steps, Step{
			Stage: "7 砂石用量", Title: "体积法（式5.5.2）",
			Formula: "m_c/ρ_c+m_f/ρ_f+m_s/ρ_s+m_g/ρ_g+m_w/ρ_w+0.01α=1；β_s=m_s/(m_s+m_g)",
			Detail: fmt.Sprintf("胶材/水/气占体积 %.4f m³，骨料可用体积 %.4f m³；按砂率 %.1f%% 与密度 砂%.0f/石%.0f 解得：砂 %.1f、石 %.1f kg/m³",
				occupied, remaining, sr.Selected, n.Dens.Sand, n.Dens.Stone, S, G),
		})
	} else {
		// 5.5.1：m_c+m_f+m_g+m_s+m_a+m_w = m_cp（假定质量 2350~2450）
		mAgg := n.AssumedDensity - C - F - w - A
		if mAgg <= 0 {
			return nil, fmt.Errorf("质量法平衡失败：假定容重 %.0f 扣除水泥 %.1f+粉煤灰 %.1f+水 %.1f+外加剂 %.2f 后骨料总量为 %.1f kg/m³，参数矛盾，请调大 assumedDensity 或核对输入",
				n.AssumedDensity, C, F, w, A, mAgg)
		}
		S = mAgg * betaS
		G = mAgg * (1 - betaS)
		r.Steps = append(r.Steps, Step{
			Stage: "7 砂石用量", Title: "质量法（式5.5.1-1/2）",
			Formula: "m_c+m_f+m_g+m_s+m_a+m_w = m_cp；m_s = β_s·(m_s+m_g)",
			Detail: fmt.Sprintf("假定拌合物质量 m_cp=%.0f kg/m³；骨料总量 m_s+m_g = %.0f−(%.1f+%.1f+%.2f+%.1f) = %.1f kg/m³；"+
				"砂 = %.1f×%.2f = %.1f；石 = %.1f×%.2f = %.1f kg/m³",
				n.AssumedDensity, n.AssumedDensity, C, F, A, w, mAgg,
				mAgg, betaS, S, mAgg, 1-betaS, G),
			Value: fmt.Sprintf("砂 %.1f / 石 %.1f kg/m³", S, G),
		})
	}
	r.SandKgM3 = S
	r.StoneKgM3 = G

	// ------------------------------------------------------------------
	// 8. 实际水胶比与强度预测校核
	// ------------------------------------------------------------------
	actualWB := w / B
	r.ActualWB = roundN(actualWB, 4)
	fbCheck := n.Raw.CementStrengthMPa
	if n.FlyAsh != nil {
		gEff := gammaF
		if n.FlyAsh.Mode == "super" {
			gEff = r.GammaF
		}
		fbCheck = n.Raw.CementStrengthMPa * gEff
	}
	predStrength := coef.AlphaA * fbCheck * (B/w - coef.AlphaB)
	r.PredictedStrengthMPa = roundN(predStrength, 2)
	r.StrengthCheckOK = predStrength >= fcu0*0.98 // 允许两位小数取整带来的 ~2% 偏差
	if predStrength < fcu0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"按最终用量反算预测 28d 强度约 %.1f MPa，低于配制强度 %.1f MPa（水胶比取整/γf 取值所致），试配时应验证或微调 W/B",
			predStrength, fcu0))
	}
	r.Steps = append(r.Steps, Step{
		Stage: "8 强度校核", Title: "由最终配合比反算预测强度",
		Formula: "f_cu,pred = αa·f_b·(B/W − αb)",
		Detail:  fmt.Sprintf("预测 f_cu ≈ %.2f MPa，配制强度要求 %.2f MPa，偏差 %+.1f%%", predStrength, fcu0, (predStrength-fcu0)/fcu0*100),
	})

	// ------------------------------------------------------------------
	// 9. 组装实验室配合比
	// ------------------------------------------------------------------
	lm := MaterialMix{
		Cement:    C,
		FlyAsh:    F,
		Water:     w,
		Admixture: A,
		Sand:      S,
		Stone:     G,
	}
	lm.TotalMass = C + F + w + A + S + G
	r.LabMix = lm

	// ------------------------------------------------------------------
	// 10. 试拌密度校正（规程 6.2.2：δ = ρ_ct/ρ_c,c，每项材料乘 δ）
	// ------------------------------------------------------------------
	if n.MeasuredDensity != nil {
		rhoCalc := lm.TotalMass
		delta := *n.MeasuredDensity / rhoCalc
		r.DensityCorrection = &DensityCorrection{
			CalculatedDensity: round1(rhoCalc),
			MeasuredDensity:   *n.MeasuredDensity,
			Factor:            roundN(delta, 4),
			Applied:           true,
		}
		lm.Cement *= delta
		lm.FlyAsh *= delta
		lm.Water *= delta
		lm.Admixture *= delta
		lm.Sand *= delta
		lm.Stone *= delta
		lm.TotalMass = *n.MeasuredDensity
		r.LabMix = lm
		r.CementKgM3 = lm.Cement
		r.FlyAshKgM3 = lm.FlyAsh
		r.WaterKgM3 = lm.Water
		r.AdmixtureKgM3 = lm.Admixture
		r.SandKgM3 = lm.Sand
		r.StoneKgM3 = lm.Stone
		r.BinderKgM3 = lm.Cement + lm.FlyAsh
		r.Steps = append(r.Steps, Step{
			Stage: "10 密度校正", Title: "配合比校正系数（式6.2.2-2）",
			Formula: "δ = ρ_ct / ρ_c,c；每项材料用量 ×δ",
			Detail:  fmt.Sprintf("计算密度 %.0f，实测密度 %.0f → δ=%.4f，全部材料用量已按 δ 校正", rhoCalc, *n.MeasuredDensity, delta),
		})
	}

	// ------------------------------------------------------------------
	// 11. 工地含水率 → 施工配合比
	// ------------------------------------------------------------------
	if n.Moisture != nil {
		cm := BuildConstruction(lm, n.Moisture, n.BatchCementKg)
		r.ConstructionMix = cm
		r.Warnings = append(r.Warnings, cm.Warnings...)
	}
	if n.BatchCementKg > 0 {
		r.Batch = BuildBatch(lm, n.BatchCementKg, nil)
		if r.ConstructionMix != nil {
			r.ConstructionMix.Batch = BuildBatch(lm, n.BatchCementKg, r.ConstructionMix)
		}
	}

	r.Warnings = append(r.Warnings,
		"以上为按 JGJ 55-2011 计算的理论配合比，须经试配（至少三个水胶比，规程6.1.5）验证强度、工作性与耐久性后正式使用")
	return r, nil
}

// TargetStrengthBasis 生成配制强度步骤文案。
func TargetStrengthBasis(n *NormalizedRequest) string {
	_, basis := TargetStrength(n.GradeNumber)
	return basis
}

func checkFlyAshMax(r *Result, cement CementType, wb float64, ratio float64) {
	max := MaxFlyAshRatio(cement, wb)
	if ratio > max+1e-9 {
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"粉煤灰掺量 %.0f%% 超过表3.0.5-1 限值 %.0f%%（%s水泥、W/B%.2f 档，钢筋混凝土），应降低掺量或经试验论证",
			ratio*100, max*100, cementLabel(cement), wb))
	}
}

func cementLabel(c CementType) string {
	if c == CementSilicate {
		return "硅酸盐"
	}
	return "普通硅酸盐"
}
