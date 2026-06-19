package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

type OrderStatus string

const (
	StatusDraft     OrderStatus = "draft"
	StatusSettled   OrderStatus = "settled"
	StatusPaid      OrderStatus = "paid"
	StatusCancelled OrderStatus = "cancelled"
)

type Order struct {
	ID             string      `json:"id"`
	OrderNo        string      `json:"orderNo"`
	CustomerName   string      `json:"customerName"`
	Origin         string      `json:"origin"`
	Destination    string      `json:"destination"`
	VehicleType    string      `json:"vehicleType"`
	DistanceKM     float64     `json:"distanceKm"`
	WeightKG       float64     `json:"weightKg"`
	Urgent         bool        `json:"urgent"`
	Remark         string      `json:"remark"`
	BaseFee        int         `json:"baseFee"`
	DistanceFee    int         `json:"distanceFee"`
	WeightFee      int         `json:"weightFee"`
	UrgentFee      int         `json:"urgentFee"`
	TotalFee       int         `json:"totalFee"`
	Status         OrderStatus `json:"status"`
	SettlementID   string      `json:"settlementId,omitempty"`
	CreatedAt      time.Time   `json:"createdAt"`
	SettledAt       *time.Time  `json:"settledAt,omitempty"`
	PaidAt          *time.Time  `json:"paidAt,omitempty"`
	CancelledAt     *time.Time  `json:"cancelledAt,omitempty"`
	PaymentMethod   string      `json:"paymentMethod,omitempty"`
	SettlementRemark string      `json:"settlementRemark,omitempty"`
}

type Settlement struct {
	ID            string    `json:"id"`
	SettlementNo  string    `json:"settlementNo"`
	OrderID       string    `json:"orderId"`
	OrderNo       string    `json:"orderNo"`
	CustomerName  string    `json:"customerName"`
	ReceivableFee int       `json:"receivableFee"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
	PaidAt        *time.Time `json:"paidAt,omitempty"`
	PaymentMethod string    `json:"paymentMethod,omitempty"`
	Remark        string    `json:"remark,omitempty"`
}

type AuditLog struct {
	ID        string    `json:"id"`
	OrderID   string    `json:"orderId"`
	Action    string    `json:"action"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

type StoreData struct {
	Orders      []Order      `json:"orders"`
	Settlements []Settlement `json:"settlements"`
	AuditLogs   []AuditLog   `json:"auditLogs"`
}

type App struct {
	mu       sync.Mutex
	dataFile string
	data     StoreData
}

type createOrderRequest struct {
	CustomerName string  `json:"customerName"`
	Origin       string  `json:"origin"`
	Destination  string  `json:"destination"`
	VehicleType  string  `json:"vehicleType"`
	DistanceKM   float64 `json:"distanceKm"`
	WeightKG     float64 `json:"weightKg"`
	Urgent       bool    `json:"urgent"`
	Remark       string  `json:"remark"`
}

type settleRequest struct {
	Remark string `json:"remark"`
}

type payRequest struct {
	PaymentMethod string `json:"paymentMethod"`
}

type BatchRowStatus string

const (
	RowStatusToConfirm  BatchRowStatus = "to_confirm"
	RowStatusHasError   BatchRowStatus = "has_error"
	RowStatusDuplicate  BatchRowStatus = "duplicate"
)

type DuplicateType string

const (
	DuplicateTypeOrderNo DuplicateType = "orderNo"
	DuplicateTypeRoute   DuplicateType = "route"
)

type BatchOrderRow struct {
	RowIndex          int               `json:"rowIndex"`
	RawData           map[string]string `json:"rawData"`
	Order             *Order            `json:"order,omitempty"`
	Errors            []string          `json:"errors,omitempty"`
	Warnings          []string          `json:"warnings,omitempty"`
	DuplicateType     DuplicateType     `json:"duplicateType,omitempty"`
	DuplicateWithRows []int             `json:"duplicateWithRows,omitempty"`
	ConflictExisting  bool              `json:"conflictExisting,omitempty"`
	ConflictReason    string            `json:"conflictReason,omitempty"`
	Status            BatchRowStatus    `json:"status"`
	Selected          bool              `json:"selected"`
}

type BatchPreviewResponse struct {
	ToConfirm  []BatchOrderRow `json:"toConfirm"`
	HasErrors  []BatchOrderRow `json:"hasErrors"`
	Duplicates []BatchOrderRow `json:"duplicates"`
	TotalRows  int             `json:"totalRows"`
}

type BatchImportRequest struct {
	FileName     string  `json:"fileName"`
	SelectedRows []int   `json:"selectedRows"`
	PreviewData  string  `json:"previewData"`
}

type BatchImportResult struct {
	RowIndex     int    `json:"rowIndex"`
	OrderNo      string `json:"orderNo,omitempty"`
	Success      bool   `json:"success"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type BatchImportResponse struct {
	SuccessCount int                 `json:"successCount"`
	FailCount    int                 `json:"failCount"`
	Results      []BatchImportResult `json:"results"`
}

var excelColumnMap = map[string]string{
	"客户名称": "customerName",
	"客户":     "customerName",
	"起点":     "origin",
	"发货地":   "origin",
	"终点":     "destination",
	"收货地":   "destination",
	"车型":     "vehicleType",
	"车辆类型": "vehicleType",
	"公里数":   "distanceKm",
	"距离":     "distanceKm",
	"里程":     "distanceKm",
	"重量kg":   "weightKg",
	"重量":     "weightKg",
	"重量KG":   "weightKg",
	"加急":     "urgent",
	"是否加急": "urgent",
	"备注":     "remark",
	"说明":     "remark",
	"订单号":   "orderNo",
	"订单编号": "orderNo",
}

func main() {
	dataFile := os.Getenv("CITY_BILLING_DATA")
	if dataFile == "" {
		dataFile = filepath.Join(".", "data.json")
	}

	app := &App{dataFile: dataFile}
	if err := app.load(); err != nil {
		log.Fatalf("load data: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/overview", app.handleOverview)
	mux.HandleFunc("/api/orders", app.handleOrders)
	mux.HandleFunc("/api/orders/", app.handleOrderAction)
	mux.HandleFunc("/api/orders/batch/preview", app.handleBatchPreview)
	mux.HandleFunc("/api/orders/batch/import", app.handleBatchImport)
	mux.HandleFunc("/api/settlements", app.handleSettlements)
	mux.HandleFunc("/api/audit-logs", app.handleAuditLogs)

	exePath, err := os.Executable()
	if err != nil {
		log.Fatalf("resolve executable path: %v", err)
	}
	frontendDir := filepath.Clean(filepath.Join(filepath.Dir(exePath), "..", "frontend"))
	mux.Handle("/", http.FileServer(http.Dir(frontendDir)))

	addr := "127.0.0.1:8327"
	log.Printf("city billing service listening on http://%s", addr)
	if err := http.ListenAndServe(addr, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

func (a *App) load() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	content, err := os.ReadFile(a.dataFile)
	if errors.Is(err, os.ErrNotExist) {
		now := time.Now()
		a.data = StoreData{
			Orders: []Order{
				newSeedOrder("ORD-20260619-001", "星河便利店", "成都高新区仓", "天府三街门店", "van", 18.4, 320, false, now.Add(-3*time.Hour)),
				newSeedOrder("ORD-20260619-002", "锦城生鲜", "龙泉分拨中心", "春熙路前置仓", "truck", 31.2, 860, true, now.Add(-90*time.Minute)),
			},
			Settlements: []Settlement{},
			AuditLogs:   []AuditLog{},
		}
		for i := range a.data.Orders {
			a.data.Orders[i].ID = newID("ord")
			a.data.AuditLogs = append(a.data.AuditLogs, AuditLog{
				ID:        newID("log"),
				OrderID:   a.data.Orders[i].ID,
				Action:    "seed",
				Message:   "初始化演示订单",
				CreatedAt: a.data.Orders[i].CreatedAt,
			})
		}
		return a.saveLocked()
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(content))) == 0 {
		a.data = StoreData{}
		return nil
	}
	return json.Unmarshal(content, &a.data)
}

func newSeedOrder(orderNo, customer, origin, destination, vehicle string, distance, weight float64, urgent bool, createdAt time.Time) Order {
	order := Order{
		OrderNo:      orderNo,
		CustomerName: customer,
		Origin:       origin,
		Destination:  destination,
		VehicleType:  vehicle,
		DistanceKM:   distance,
		WeightKG:     weight,
		Urgent:       urgent,
		Status:       StatusDraft,
		CreatedAt:    createdAt,
		Remark:       "种子演示数据",
	}
	applyPricing(&order)
	return order
}

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	var totalOrders, draftOrders, settledOrders, paidOrders, cancelledOrders int
	var receivable, paid int
	for _, order := range a.data.Orders {
		totalOrders++
		switch order.Status {
		case StatusDraft:
			draftOrders++
			receivable += order.TotalFee
		case StatusSettled:
			settledOrders++
			receivable += order.TotalFee
		case StatusPaid:
			paidOrders++
			paid += order.TotalFee
		case StatusCancelled:
			cancelledOrders++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"totalOrders":     totalOrders,
		"draftOrders":     draftOrders,
		"settledOrders":   settledOrders,
		"paidOrders":      paidOrders,
		"cancelledOrders": cancelledOrders,
		"receivableFee":   receivable,
		"paidFee":         paid,
	})
}

func (a *App) handleOrders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.mu.Lock()
		orders := append([]Order(nil), a.data.Orders...)
		a.mu.Unlock()
		sort.Slice(orders, func(i, j int) bool {
			return orders[i].CreatedAt.After(orders[j].CreatedAt)
		})
		writeJSON(w, http.StatusOK, orders)
	case http.MethodPost:
		var req createOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
			return
		}
		order, err := buildOrder(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		a.mu.Lock()
		a.data.Orders = append(a.data.Orders, order)
		a.appendAuditLocked(order.ID, "create", "创建订单并完成自动计费")
		err = a.saveLocked()
		a.mu.Unlock()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "保存订单失败")
			return
		}
		writeJSON(w, http.StatusCreated, order)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleOrderAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/orders/"), "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	id, action := parts[0], parts[1]
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	switch action {
	case "settle":
		var req settleRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		a.settleOrder(w, id, req.Remark)
	case "pay":
		var req payRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		a.payOrder(w, id, req.PaymentMethod)
	case "cancel":
		a.cancelOrder(w, id)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (a *App) settleOrder(w http.ResponseWriter, orderID, remark string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.findOrderIndex(orderID)
	if idx < 0 {
		writeError(w, http.StatusNotFound, "订单不存在")
		return
	}
	order := &a.data.Orders[idx]
	if order.Status != StatusDraft {
		writeError(w, http.StatusConflict, "只有待结算订单可以生成结算单")
		return
	}
	now := time.Now()
	settlement := Settlement{
		ID:            newID("set"),
		SettlementNo:  nextBizNo("SET"),
		OrderID:       order.ID,
		OrderNo:       order.OrderNo,
		CustomerName:  order.CustomerName,
		ReceivableFee: order.TotalFee,
		Status:        "unpaid",
		CreatedAt:     now,
		Remark:        strings.TrimSpace(remark),
	}
	order.Status = StatusSettled
	order.SettlementID = settlement.ID
	order.SettledAt = &now
	order.SettlementRemark = settlement.Remark
	a.data.Settlements = append(a.data.Settlements, settlement)
	a.appendAuditLocked(order.ID, "settle", "生成结算单 "+settlement.SettlementNo)

	if err := a.saveLocked(); err != nil {
		writeError(w, http.StatusInternalServerError, "保存结算单失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order, "settlement": settlement})
}

func (a *App) payOrder(w http.ResponseWriter, orderID, paymentMethod string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.findOrderIndex(orderID)
	if idx < 0 {
		writeError(w, http.StatusNotFound, "订单不存在")
		return
	}
	order := &a.data.Orders[idx]
	if order.Status != StatusSettled {
		writeError(w, http.StatusConflict, "只有已出结算单的订单可以确认收款")
		return
	}
	paymentMethod = strings.TrimSpace(paymentMethod)
	if paymentMethod == "" {
		writeError(w, http.StatusBadRequest, "请选择收款方式")
		return
	}

	now := time.Now()
	order.Status = StatusPaid
	order.PaidAt = &now
	order.PaymentMethod = paymentMethod

	for i := range a.data.Settlements {
		if a.data.Settlements[i].ID == order.SettlementID {
			a.data.Settlements[i].Status = "paid"
			a.data.Settlements[i].PaidAt = &now
			a.data.Settlements[i].PaymentMethod = paymentMethod
			break
		}
	}
	a.appendAuditLocked(order.ID, "pay", "确认收款："+paymentMethod)

	if err := a.saveLocked(); err != nil {
		writeError(w, http.StatusInternalServerError, "保存收款状态失败")
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (a *App) cancelOrder(w http.ResponseWriter, orderID string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.findOrderIndex(orderID)
	if idx < 0 {
		writeError(w, http.StatusNotFound, "订单不存在")
		return
	}
	order := &a.data.Orders[idx]
	if order.Status == StatusPaid {
		writeError(w, http.StatusConflict, "已收款订单不能取消")
		return
	}
	if order.Status == StatusCancelled {
		writeError(w, http.StatusConflict, "订单已取消")
		return
	}
	now := time.Now()
	order.Status = StatusCancelled
	order.CancelledAt = &now
	a.appendAuditLocked(order.ID, "cancel", "取消订单")

	if err := a.saveLocked(); err != nil {
		writeError(w, http.StatusInternalServerError, "保存取消状态失败")
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (a *App) handleSettlements(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	a.mu.Lock()
	settlements := append([]Settlement(nil), a.data.Settlements...)
	a.mu.Unlock()
	sort.Slice(settlements, func(i, j int) bool {
		return settlements[i].CreatedAt.After(settlements[j].CreatedAt)
	})
	writeJSON(w, http.StatusOK, settlements)
}

func (a *App) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	a.mu.Lock()
	logs := append([]AuditLog(nil), a.data.AuditLogs...)
	a.mu.Unlock()
	sort.Slice(logs, func(i, j int) bool {
		return logs[i].CreatedAt.After(logs[j].CreatedAt)
	})
	writeJSON(w, http.StatusOK, logs)
}

func (a *App) handleBatchPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "文件解析失败："+err.Error())
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取文件失败："+err.Error())
		return
	}
	defer file.Close()

	tempFile, err := os.CreateTemp("", "batch-import-*.xlsx")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建临时文件失败")
		return
	}
	defer os.Remove(tempFile.Name())
	defer tempFile.Close()

	if _, err := io.Copy(tempFile, file); err != nil {
		writeError(w, http.StatusInternalServerError, "保存临时文件失败")
		return
	}

	rows, err := parseExcel(tempFile.Name())
	if err != nil {
		writeError(w, http.StatusBadRequest, "Excel 解析失败："+err.Error())
		return
	}

	a.mu.Lock()
	existingOrderNos := make(map[string]bool)
	for _, o := range a.data.Orders {
		existingOrderNos[o.OrderNo] = true
	}
	a.mu.Unlock()

	processed := processBatchRows(rows, existingOrderNos)

	writeJSON(w, http.StatusOK, processed)
}

func (a *App) handleBatchImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req BatchImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败："+err.Error())
		return
	}

	if len(req.SelectedRows) == 0 {
		writeError(w, http.StatusBadRequest, "请至少选择一行要导入的数据")
		return
	}

	var previewData BatchPreviewResponse
	if err := json.Unmarshal([]byte(req.PreviewData), &previewData); err != nil {
		writeError(w, http.StatusBadRequest, "预览数据解析失败")
		return
	}

	allRows := make(map[int]BatchOrderRow)
	for _, row := range previewData.ToConfirm {
		allRows[row.RowIndex] = row
	}
	for _, row := range previewData.HasErrors {
		allRows[row.RowIndex] = row
	}
	for _, row := range previewData.Duplicates {
		allRows[row.RowIndex] = row
	}

	selectedSet := make(map[int]bool)
	for _, idx := range req.SelectedRows {
		selectedSet[idx] = true
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	existingOrderNos := make(map[string]bool)
	for _, o := range a.data.Orders {
		existingOrderNos[o.OrderNo] = true
	}

	var results []BatchImportResult
	successCount := 0
	failCount := 0

	now := time.Now()
	for _, rowIdx := range req.SelectedRows {
		row, ok := allRows[rowIdx]
		if !ok {
			failCount++
			results = append(results, BatchImportResult{
				RowIndex:     rowIdx,
				Success:      false,
				ErrorMessage: "行数据不存在",
			})
			continue
		}

		if row.Order == nil {
			failCount++
			results = append(results, BatchImportResult{
				RowIndex:     rowIdx,
				Success:      false,
				ErrorMessage: "该行数据有误，无法导入",
			})
			continue
		}

		if existingOrderNos[row.Order.OrderNo] {
			failCount++
			results = append(results, BatchImportResult{
				RowIndex:     rowIdx,
				OrderNo:      row.Order.OrderNo,
				Success:      false,
				ErrorMessage: "订单号已存在，不允许覆盖",
			})
			continue
		}

		row.Order.ID = newID("ord")
		row.Order.CreatedAt = now
		if row.Order.Remark == "" {
			row.Order.Remark = fmt.Sprintf("批量导入自 %s", req.FileName)
		} else {
			row.Order.Remark = fmt.Sprintf("%s（批量导入自 %s）", row.Order.Remark, req.FileName)
		}

		a.data.Orders = append(a.data.Orders, *row.Order)
		existingOrderNos[row.Order.OrderNo] = true

		a.appendAuditLocked(row.Order.ID, "batch_import", fmt.Sprintf("批量导入订单 %s，来自文件 %s", row.Order.OrderNo, req.FileName))

		successCount++
		results = append(results, BatchImportResult{
			RowIndex: rowIdx,
			OrderNo:  row.Order.OrderNo,
			Success:  true,
		})
	}

	if successCount > 0 {
		if err := a.saveLocked(); err != nil {
			writeError(w, http.StatusInternalServerError, "保存数据失败："+err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, BatchImportResponse{
		SuccessCount: successCount,
		FailCount:    failCount,
		Results:      results,
	})
}

func parseExcel(filename string) ([]map[string]string, error) {
	f, err := excelize.OpenFile(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sheetName := f.GetSheetName(0)
	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, err
	}

	if len(rows) < 2 {
		return nil, errors.New("Excel 文件为空或只有表头")
	}

	headerRow := rows[0]
	headerMap := make(map[int]string)
	for colIdx, cell := range headerRow {
		cell = strings.TrimSpace(cell)
		if field, ok := excelColumnMap[cell]; ok {
			headerMap[colIdx] = field
		}
	}

	requiredFields := []string{"customerName", "origin", "destination"}
	for _, req := range requiredFields {
		found := false
		for _, v := range headerMap {
			if v == req {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("缺少必要列：%s", req)
		}
	}

	var result []map[string]string
	for rowIdx := 1; rowIdx < len(rows); rowIdx++ {
		row := rows[rowIdx]
		rowData := make(map[string]string)
		hasData := false
		for colIdx, field := range headerMap {
			if colIdx < len(row) {
				value := strings.TrimSpace(row[colIdx])
				rowData[field] = value
				if value != "" {
					hasData = true
				}
			}
		}
		if hasData {
			result = append(result, rowData)
		}
	}

	return result, nil
}

func processBatchRows(rows []map[string]string, existingOrderNos map[string]bool) BatchPreviewResponse {
	var allRows []BatchOrderRow

	for i, raw := range rows {
		rowIdx := i + 2
		row := BatchOrderRow{
			RowIndex: rowIdx,
			RawData:  raw,
			Selected: true,
		}

		var errs []string
		customerName := strings.TrimSpace(raw["customerName"])
		origin := strings.TrimSpace(raw["origin"])
		destination := strings.TrimSpace(raw["destination"])
		vehicleType := strings.TrimSpace(raw["vehicleType"])
		distanceStr := strings.TrimSpace(raw["distanceKm"])
		weightStr := strings.TrimSpace(raw["weightKg"])
		urgentStr := strings.TrimSpace(raw["urgent"])
		remark := strings.TrimSpace(raw["remark"])
		orderNo := strings.TrimSpace(raw["orderNo"])

		if customerName == "" {
			errs = append(errs, "客户名称不能为空")
		}
		if origin == "" {
			errs = append(errs, "起点不能为空")
		}
		if destination == "" {
			errs = append(errs, "终点不能为空")
		}

		var distanceKM, weightKG float64
		var err error

		if distanceStr == "" {
			errs = append(errs, "公里数不能为空")
		} else {
			distanceKM, err = strconv.ParseFloat(distanceStr, 64)
			if err != nil {
				errs = append(errs, "公里数格式不正确")
			} else if distanceKM <= 0 {
				errs = append(errs, "公里数必须大于 0")
			}
		}

		if weightStr == "" {
			errs = append(errs, "重量不能为空")
		} else {
			weightKG, err = strconv.ParseFloat(weightStr, 64)
			if err != nil {
				errs = append(errs, "重量格式不正确")
			} else if weightKG <= 0 {
				errs = append(errs, "重量必须大于 0")
			}
		}

		urgent := false
		if urgentStr != "" {
			urgentStrLower := strings.ToLower(urgentStr)
			urgent = urgentStrLower == "是" || urgentStrLower == "yes" || urgentStrLower == "true" || urgentStrLower == "1" || urgentStrLower == "加急"
		}

		if vehicleType == "" {
			vehicleType = "van"
		} else {
			validTypes := map[string]bool{"bike": true, "van": true, "truck": true}
			if !validTypes[vehicleType] {
				vehicleTypeMap := map[string]string{"电动车": "bike", "面包车": "van", "厢货": "truck", "小货车": "truck"}
				if mapped, ok := vehicleTypeMap[vehicleType]; ok {
					vehicleType = mapped
				} else {
					row.Warnings = append(row.Warnings, "车型不识别，默认使用面包车")
					vehicleType = "van"
				}
			}
		}

		if orderNo != "" && existingOrderNos[orderNo] {
			row.ConflictExisting = true
			row.ConflictReason = "订单号已存在，不允许覆盖"
			errs = append(errs, row.ConflictReason)
		}

		row.Errors = errs

		if len(errs) == 0 {
			order := Order{
				ID:           newID("ord"),
				OrderNo:      orderNo,
				CustomerName: customerName,
				Origin:       origin,
				Destination:  destination,
				VehicleType:  vehicleType,
				DistanceKM:   distanceKM,
				WeightKG:     weightKG,
				Urgent:       urgent,
				Remark:       remark,
				Status:       StatusDraft,
				CreatedAt:    time.Now(),
			}
			if order.OrderNo == "" {
				order.OrderNo = nextBizNo("ORD")
			}
			applyPricing(&order)
			row.Order = &order
			row.Status = RowStatusToConfirm
		} else {
			row.Status = RowStatusHasError
		}

		allRows = append(allRows, row)
	}

	orderNoIndex := make(map[string][]int)
	routeIndex := make(map[string][]int)
	for i, row := range allRows {
		if row.Order != nil {
			orderNoIndex[row.Order.OrderNo] = append(orderNoIndex[row.Order.OrderNo], i)
		}
		origin := strings.TrimSpace(row.RawData["origin"])
		dest := strings.TrimSpace(row.RawData["destination"])
		if origin != "" && dest != "" {
			routeKey := origin + "|" + dest
			routeIndex[routeKey] = append(routeIndex[routeKey], i)
		}
	}

	for _, indices := range orderNoIndex {
		if len(indices) > 1 {
			for _, idx := range indices {
				if allRows[idx].Status == RowStatusToConfirm {
					allRows[idx].Status = RowStatusDuplicate
					allRows[idx].DuplicateType = DuplicateTypeOrderNo
					allRows[idx].Selected = false
					for _, otherIdx := range indices {
						if otherIdx != idx {
							allRows[idx].DuplicateWithRows = append(allRows[idx].DuplicateWithRows, allRows[otherIdx].RowIndex)
						}
					}
					allRows[idx].Warnings = append(allRows[idx].Warnings, "文件内存在相同订单号")
				}
			}
		}
	}

	for _, indices := range routeIndex {
		if len(indices) > 1 {
			for _, idx := range indices {
				if allRows[idx].Status == RowStatusToConfirm {
					allRows[idx].Status = RowStatusDuplicate
					allRows[idx].DuplicateType = DuplicateTypeRoute
					allRows[idx].Selected = false
					for _, otherIdx := range indices {
						if otherIdx != idx {
							allRows[idx].DuplicateWithRows = append(allRows[idx].DuplicateWithRows, allRows[otherIdx].RowIndex)
						}
					}
					allRows[idx].Warnings = append(allRows[idx].Warnings, "文件内存在相同起终点线路")
				}
			}
		}
	}

	var toConfirm, hasErrors, duplicates []BatchOrderRow
	for _, row := range allRows {
		switch row.Status {
		case RowStatusToConfirm:
			toConfirm = append(toConfirm, row)
		case RowStatusHasError:
			hasErrors = append(hasErrors, row)
		case RowStatusDuplicate:
			duplicates = append(duplicates, row)
		}
	}

	return BatchPreviewResponse{
		ToConfirm:  toConfirm,
		HasErrors:  hasErrors,
		Duplicates: duplicates,
		TotalRows:  len(allRows),
	}
}

func buildOrder(req createOrderRequest) (Order, error) {
	req.CustomerName = strings.TrimSpace(req.CustomerName)
	req.Origin = strings.TrimSpace(req.Origin)
	req.Destination = strings.TrimSpace(req.Destination)
	req.VehicleType = strings.TrimSpace(req.VehicleType)
	if req.CustomerName == "" || req.Origin == "" || req.Destination == "" {
		return Order{}, errors.New("客户、起点和终点都不能为空")
	}
	if req.VehicleType == "" {
		req.VehicleType = "van"
	}
	if req.DistanceKM <= 0 {
		return Order{}, errors.New("配送公里数必须大于 0")
	}
	if req.WeightKG <= 0 {
		return Order{}, errors.New("货物重量必须大于 0")
	}
	order := Order{
		ID:           newID("ord"),
		OrderNo:      nextBizNo("ORD"),
		CustomerName: req.CustomerName,
		Origin:       req.Origin,
		Destination:  req.Destination,
		VehicleType:  req.VehicleType,
		DistanceKM:   req.DistanceKM,
		WeightKG:     req.WeightKG,
		Urgent:       req.Urgent,
		Remark:       strings.TrimSpace(req.Remark),
		Status:       StatusDraft,
		CreatedAt:    time.Now(),
	}
	applyPricing(&order)
	return order, nil
}

func applyPricing(order *Order) {
	baseFeeByVehicle := map[string]int{
		"bike":  1500,
		"van":   2800,
		"truck": 4600,
	}
	base, ok := baseFeeByVehicle[order.VehicleType]
	if !ok {
		base = baseFeeByVehicle["van"]
		order.VehicleType = "van"
	}
	order.BaseFee = base
	order.DistanceFee = int(math.Round(order.DistanceKM * 420))
	overWeight := math.Max(0, order.WeightKG-100)
	order.WeightFee = int(math.Round(overWeight * 8))
	if order.Urgent {
		order.UrgentFee = int(math.Round(float64(order.BaseFee+order.DistanceFee+order.WeightFee) * 0.18))
	}
	order.TotalFee = order.BaseFee + order.DistanceFee + order.WeightFee + order.UrgentFee
}

func (a *App) findOrderIndex(id string) int {
	for i := range a.data.Orders {
		if a.data.Orders[i].ID == id {
			return i
		}
	}
	return -1
}

func (a *App) appendAuditLocked(orderID, action, message string) {
	a.data.AuditLogs = append(a.data.AuditLogs, AuditLog{
		ID:        newID("log"),
		OrderID:   orderID,
		Action:    action,
		Message:   message,
		CreatedAt: time.Now(),
	})
}

func (a *App) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(a.dataFile), 0755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(a.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.dataFile, content, 0644)
}

func nextBizNo(prefix string) string {
	return fmt.Sprintf("%s-%s-%04d", prefix, time.Now().Format("20060102-150405"), time.Now().Nanosecond()%10000)
}

func newID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
