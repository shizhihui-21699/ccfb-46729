package mix

import "fmt"

// addStep 追加一条计算步骤。
func addStep(r *Result, stage, title, formula, detail string, args ...any) {
	r.Steps = append(r.Steps, Step{
		Stage:   stage,
		Title:   title,
		Formula: formula,
		Detail:  fmt.Sprintf(detail, args...),
	})
}

// BuildConstruction 依据实验室配合比（干燥骨料基准）与现场砂石含水率，
// 换算施工配合比。
//
// 换算关系（每 m³）：
//
//	湿砂量   = m_s ·(1 + w_s)
//	湿石量   = m_g ·(1 + w_g)
//	砂带入水 = m_s · w_s
//	石带入水 = m_g · w_g
//	现场补加水 = m_w − m_s·w_s − m_g·w_g   （保证总用水量仍为设计 m_w）
//
// 含水率以百分数给出（SandPercent=5 表示 5%）。
func BuildConstruction(lab MaterialMix, m *MoistureSpec, batchCementKg float64) *ConstructionMix {
	sW := m.SandPercent / 100
	gW := m.StonePercent / 100

	sandWater := lab.Sand * sW
	stoneWater := lab.Stone * gW
	wetSand := lab.Sand * (1 + sW)
	wetStone := lab.Stone * (1 + gW)
	addedWater := lab.Water - sandWater - stoneWater

	cm := &ConstructionMix{
		SandMoisturePercent:  m.SandPercent,
		StoneMoisturePercent: m.StonePercent,
		WetSandKgM3:          round1(wetSand),
		WetStoneKgM3:         round1(wetStone),
		SandWaterKgM3:        round1(sandWater),
		StoneWaterKgM3:       round1(stoneWater),
		AddedWaterKgM3:       round1(addedWater),
		TotalWaterKgM3:       round1(addedWater + sandWater + stoneWater),
		CementKgM3:           round1(lab.Cement),
		FlyAshKgM3:           round1(lab.FlyAsh),
		AdmixtureKgM3:        round1(lab.Admixture),
		Warnings:             []string{},
	}

	if m.SandPercent > 0 || m.StonePercent > 0 {
		cm.waterBalanceNote(lab.Water)
	}
	if addedWater < -1e-6 {
		cm.Warnings = append(cm.Warnings, fmt.Sprintf(
			"砂石含水带入的水已达 %.1f kg/m³，超过设计用水量 %.1f kg/m³（缺口 %.1f kg）：现场不应再加水，"+
				"且应重新核定用水量/水胶比（含水率过高或骨料未晾干），否则坍落度与强度失控",
			sandWater+stoneWater, lab.Water, -addedWater))
	} else if addedWater < 1 {
		cm.Warnings = append(cm.Warnings, fmt.Sprintf(
			"砂石含水已基本抵满设计用水量，现场补加水仅 %.1f kg/m³，配料时注意计量精度", addedWater))
	}
	if m.SandPercent > 8 || m.StonePercent > 3 {
		cm.Warnings = append(cm.Warnings,
			fmt.Sprintf("含水率偏高（砂 %.1f%%、石 %.1f%%），建议实测复核并关注骨料级配与含泥量", m.SandPercent, m.StonePercent))
	}

	if batchCementKg > 0 && lab.Cement > 0 {
		cm.Batch = BuildBatch(lab, batchCementKg, cm)
	}
	return cm
}

func (cm *ConstructionMix) waterBalanceNote(labWater float64) {
	// 闭合校验：补加水 + 骨料带入水 == 实验室设计用水。
	if d := cm.TotalWaterKgM3 - round1(labWater); abs(d) > 0.2 {
		cm.Warnings = append(cm.Warnings, fmt.Sprintf("水量闭合偏差 %.2f kg/m³，请核对", d))
	}
}

// BuildBatch 以每盘水泥用量为基准计算每盘配料。
// cm 非 nil 时同时给出施工态（湿砂/湿石/补加水）每盘用量。
func BuildBatch(lab MaterialMix, batchCementKg float64, cm *ConstructionMix) *BatchMix {
	scale := batchCementKg / lab.Cement
	b := &BatchMix{
		BatchCementKg: round1(batchCementKg),
		Scale:         roundN(scale, 4),
		Cement:        round1(lab.Cement * scale),
		FlyAsh:        round1(lab.FlyAsh * scale),
		Water:         round1(lab.Water * scale),
		Admixture:     round1(lab.Admixture * scale),
		Sand:          round1(lab.Sand * scale),
		Stone:         round1(lab.Stone * scale),
	}
	if cm != nil {
		b.WetSand = round1(cm.WetSandKgM3 * scale)
		b.WetStone = round1(cm.WetStoneKgM3 * scale)
		b.AddedWater = round1(cm.AddedWaterKgM3 * scale)
	}
	return b
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
