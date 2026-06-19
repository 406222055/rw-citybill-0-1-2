//go:build ignore

package main

import (
	"fmt"
	"log"

	"github.com/xuri/excelize/v2"
)

func main() {
	f := excelize.NewFile()
	sheetName := "Sheet1"
	index, err := f.NewSheet(sheetName)
	if err != nil {
		log.Fatal(err)
	}

	headers := []string{"客户名称", "起点", "终点", "车型", "公里数", "重量kg", "加急", "备注", "订单号"}
	for col, header := range headers {
		cell := fmt.Sprintf("%s1", string(rune('A'+col)))
		f.SetCellValue(sheetName, cell, header)
	}

	testData := [][]interface{}{
		{"大客户A", "成都高新区仓", "天府三街门店", "面包车", "15.5", "250", "否", "常规配送", ""},
		{"大客户A", "成都高新区仓", "天府五街门店", "厢货", "22.3", "500", "是", "生鲜加急", ""},
		{"大客户B", "龙泉分拨中心", "春熙路前置仓", "电动车", "8.2", "80", "否", "", ""},
		{"大客户B", "龙泉分拨中心", "春熙路前置仓", "van", "8.2", "85", "否", "同路线疑似重复", ""},
		{"大客户C", "双流机场仓", "天府广场", "truck", "18.0", "1200", "是", "加急大件", "ORD-TEST-001"},
		{"大客户C", "双流机场仓", "天府广场", "truck", "18.0", "1100", "否", "同路线+同订单号", "ORD-TEST-001"},
		{"大客户D", "", "软件园", "van", "abc", "300", "否", "起点为空+公里数格式错误", ""},
		{"大客户D", "温江仓", "软件园", "van", "12.5", "-5", "否", "重量为负数", ""},
		{"大客户E", "郫县仓", "红光门店", "面包车", "10.0", "150", "是", "ORD-20260619-001已存在", "ORD-20260619-001"},
	}

	for rowIdx, rowData := range testData {
		for col, value := range rowData {
			cell := fmt.Sprintf("%s%d", string(rune('A'+col)), rowIdx+2)
			f.SetCellValue(sheetName, cell, value)
		}
	}

	f.SetActiveSheet(index)
	if err := f.SaveAs("../test_orders.xlsx"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("测试 Excel 文件已生成: test_orders.xlsx")
	fmt.Println("包含测试场景：")
	fmt.Println("1. 正常数据（待确认导入）")
	fmt.Println("2. 同文件内相同起终点（疑似重复）")
	fmt.Println("3. 同文件内相同订单号（疑似重复）")
	fmt.Println("4. 数据格式错误（有错误需修正）")
	fmt.Println("5. 与历史订单号冲突（有错误需修正）")
}
