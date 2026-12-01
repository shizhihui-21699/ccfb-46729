// Command mixcalc 是配合比设计的命令行入口，便于脚本/调试与离线验算。
//
// 用法一（四要素 + 默认站常用外加剂）：
//
//	go run ./cmd/mixcalc -grade C30 -slump 160 -size 31.5 -fce 48
//
// 用法二（完整请求 JSON 文件，字段同 POST /api/v1/design）：
//
//	go run ./cmd/mixcalc -request examples/c30-flyash.json
//	cat req.json | go run ./cmd/mixcalc -request -
//
// 加 -json-out 输出完整 JSON 结果。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"concretemix/internal/mix"
)

func main() {
	var req mix.Request

	grade := flag.String("grade", "C30", "强度等级，如 C30")
	slump := flag.Float64("slump", 160, "坍落度 mm")
	size := flag.Float64("size", 31.5, "粗骨料最大粒径 mm")
	fce := flag.Float64("fce", 48.0, "水泥实测28d抗压强度 MPa")
	agg := flag.String("agg", "crushed", "粗骨料品种 crushed|pebble")
	env := flag.String("env", "I", "环境类别 I|IIa|IIb|IIIa|IIIb")
	noAdmix := flag.Bool("no-admix", false, "不掺外加剂（默认按聚羧酸 减水20%/掺量1.2%）")
	faRatio := flag.Float64("fa", -1, "粉煤灰掺量(占胶材比例，如 0.2)；<0 表示不掺")
	sandMoist := flag.Float64("sand-moist", -1, "砂含水率 %")
	stoneMoist := flag.Float64("stone-moist", -1, "石含水率 %")
	batch := flag.Float64("batch", 0, "每盘水泥用量 kg")
	requestFile := flag.String("request", "", "完整请求 JSON 文件路径（- 表示标准输入）；给出后忽略其他参数")
	jsonOut := flag.Bool("json-out", false, "输出完整 JSON 结果")
	flag.Parse()

	if *requestFile != "" {
		var data []byte
		var err error
		if *requestFile == "-" {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(*requestFile)
		}
		if err != nil {
			fatal("读取请求文件失败: %v", err)
		}
		if err := json.Unmarshal(data, &req); err != nil {
			fatal("请求 JSON 解析失败: %v", err)
		}
	} else {
		req = mix.Request{
			Grade:             *grade,
			SlumpMM:           *slump,
			MaxAggSizeMM:      *size,
			CementStrengthMPa: *fce,
			AggregateType:     *agg,
			Environment:       *env,
			Admixture:         &mix.AdmixtureSpec{Enabled: !*noAdmix},
			BatchCementKg:     *batch,
		}
		if !*noAdmix {
			req.Admixture.Name = "聚羧酸高性能减水剂(CLI默认)"
			req.Admixture.WaterReductionRate = 0.20
			req.Admixture.DosageRate = 0.012
		}
		if *faRatio >= 0 {
			req.FlyAsh = &mix.FlyAshSpec{Enabled: true, Grade: "II", Mode: "ratio", Ratio: *faRatio}
		}
		if *sandMoist >= 0 || *stoneMoist >= 0 {
			req.Moisture = &mix.MoistureSpec{SandPercent: max0(*sandMoist), StonePercent: max0(*stoneMoist)}
		}
	}

	res, err := mix.Design(req)
	if err != nil {
		fatal("设计失败: %v", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return
	}
	printHuman(res)
}

func printHuman(r *mix.Result) {
	line := strings.Repeat("=", 64)
	fmt.Println(line)
	fmt.Printf("混凝土配合比设计结果  %s  坍落度 %.0fmm  最大粒径 %.1fmm  %s\n",
		r.Grade, r.SlumpMM, r.MaxAggSizeMM, aggLabel(r.AggregateType))
	fmt.Println(line)
	fmt.Printf("配制强度 fcu,0      : %.2f MPa  (%s)\n", r.TargetStrengthMPa, r.TargetStrengthBasis)
	fmt.Printf("强度水胶比(直算)    : %.4f\n", r.StrengthWBRaw)
	fmt.Printf("耐久性最大水胶比    : %.2f  (%s)\n", r.DurabilityMaxWB, r.DurabilitySource)
	fmt.Printf("采用水胶比 W/B      : %.2f  (%s控制)\n", r.DesignWB, governLabel(r.WBGovernedBy))
	if r.GammaF != 0 && r.FlyAshKgM3 > 0 {
		fmt.Printf("粉煤灰影响系数 γf   : %.2f  胶材强度 fb=%.2f MPa\n", r.GammaF, r.BinderStrengthMPa)
	}
	fmt.Printf("用水量              : %.1f kg/m³  (查表 %.1f%s)\n", r.WaterKgM3, r.WaterLookup.TableWater, admNote(r))
	fmt.Printf("胶凝材料总量        : %.1f kg/m³  (最小限值 %.0f%s)\n", r.BinderKgM3, r.BinderMinKgM3, floorNote(r))
	fmt.Println("----------------------------------------------------------------")
	fmt.Printf("  水泥   m_c  : %8.1f kg/m³\n", r.CementKgM3)
	if r.FlyAshKgM3 > 0.05 {
		fmt.Printf("  粉煤灰 m_f  : %8.1f kg/m³  (%s)\n", r.FlyAshKgM3, r.FlyAshMode)
	}
	fmt.Printf("  水     m_w  : %8.1f kg/m³\n", r.WaterKgM3)
	fmt.Printf("  外加剂 m_a  : %8.2f kg/m³\n", r.AdmixtureKgM3)
	fmt.Printf("  砂     m_s  : %8.1f kg/m³  (砂率 %.1f%%)\n", r.SandKgM3, r.SandRatioUsed)
	fmt.Printf("  石     m_g  : %8.1f kg/m³\n", r.StoneKgM3)
	fmt.Printf("  合计         : %8.1f kg/m³\n", r.LabMix.TotalMass)
	fmt.Printf("预测28d强度      : %.2f MPa（配制要求 %.2f）\n", r.PredictedStrengthMPa, r.TargetStrengthMPa)

	if cm := r.ConstructionMix; cm != nil {
		fmt.Println("----------------------------------------------------------------")
		fmt.Println("施工配合比（含水率换算）:")
		fmt.Printf("  湿砂称量 : %.1f kg/m³（砂含水 %.1f%%，带入水 %.1f）\n", cm.WetSandKgM3, cm.SandMoisturePercent, cm.SandWaterKgM3)
		fmt.Printf("  湿石称量 : %.1f kg/m³（石含水 %.1f%%，带入水 %.1f）\n", cm.WetStoneKgM3, cm.StoneMoisturePercent, cm.StoneWaterKgM3)
		fmt.Printf("  现场补加水: %.1f kg/m³（总水闭合 %.1f）\n", cm.AddedWaterKgM3, cm.TotalWaterKgM3)
		if cm.Batch != nil {
			b := cm.Batch
			fmt.Printf("  每盘(水泥%.0fkg): 湿砂 %.1f 湿石 %.1f 补加水 %.1f 水泥 %.1f 粉煤灰 %.1f 外加剂 %.2f\n",
				b.BatchCementKg, b.WetSand, b.WetStone, b.AddedWater, b.Cement, b.FlyAsh, b.Admixture)
		}
	}
	if r.Batch != nil && r.ConstructionMix == nil {
		b := r.Batch
		fmt.Println("----------------------------------------------------------------")
		fmt.Printf("每盘配料(水泥 %.0f kg, 系数 %.4f): 水泥 %.1f 粉煤灰 %.1f 水 %.1f 外加剂 %.2f 砂 %.1f 石 %.1f\n",
			b.BatchCementKg, b.Scale, b.Cement, b.FlyAsh, b.Water, b.Admixture, b.Sand, b.Stone)
	}
	if len(r.Warnings) > 0 {
		fmt.Println("----------------------------------------------------------------")
		fmt.Println("提示:")
		for _, w := range r.Warnings {
			fmt.Printf("  ! %s\n", w)
		}
	}
	fmt.Println(line)
	fmt.Println("完整步骤与 JSON 见 -json-out；HTTP 服务: go run ./cmd/mixserver")
}

func aggLabel(a string) string {
	if a == "pebble" {
		return "卵石"
	}
	return "碎石"
}
func governLabel(g string) string {
	if g == "durability" {
		return "耐久性"
	}
	return "强度"
}
func admNote(r *mix.Result) string {
	if r.WaterReductionRate > 0 {
		return fmt.Sprintf("，减水率 %.0f%%", r.WaterReductionRate*100)
	}
	return ""
}
func floorNote(r *mix.Result) string {
	if r.BinderFloorApplied {
		return "，最小值已控制"
	}
	return ""
}
func max0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}
func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
