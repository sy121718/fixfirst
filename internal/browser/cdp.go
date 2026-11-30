package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

var (
	// ErrCDPMethodNotAllowed 表示 CDP 方法不在只读白名单中。
	ErrCDPMethodNotAllowed = errors.New("CDP 方法不在只读白名单中")
	// ErrExpressionNotAllowed 表示 Runtime.evaluate 表达式不在只读白名单中。
	ErrExpressionNotAllowed = errors.New("Runtime.evaluate 表达式不在只读白名单中")
)

// 只读 CDP 方法白名单；不提供 Input.* / Network.getCookies / Storage.* 等写或凭据方法。
var allowedCDPMethods = map[string]bool{
	"Runtime.evaluate":          true,
	"DOM.getDocument":           true,
	"DOM.getOuterHTML":          true,
	"Page.getNavigationHistory": true,
	"Page.captureScreenshot":    true, // 仅人工证据，不作为数值来源
}

// 只读 JS 表达式白名单；Go 侧只生成固定表达式，绝不接收任意 JS。
var allowedExpressions = map[string]string{
	"document.documentElement.outerHTML": "outerHTML",
	"document.body.innerText":            "innerText",
	"location.href":                      "href",
	"document.title":                     "title",
	"document.readyState":                "readyState",
}

// IsAllowedCDPMethod 判断 CDP 方法是否允许。
func IsAllowedCDPMethod(method string) bool { return allowedCDPMethods[method] }

// EvalExpression 把白名单表达式转换为 Runtime.evaluate 的安全参数。
func EvalExpression(expression string) (json.RawMessage, error) {
	if _, ok := allowedExpressions[expression]; !ok {
		return nil, ErrExpressionNotAllowed
	}
	params, err := json.Marshal(map[string]any{
		"expression": expression, "returnByValue": true, "awaitPromise": false,
	})
	if err != nil {
		return nil, err
	}
	return params, nil
}

// CDPResult 是 Runtime.evaluate 的返回形态。
type CDPResult struct {
	Result struct {
		Type  string `json:"type"`
		Value any    `json:"value"`
	} `json:"result"`
	ExceptionDetails json.RawMessage `json:"exceptionDetails,omitempty"`
}

// CDPTab 描述一次 CDP 调用的目标标签。
type CDPTab struct {
	ID        int64
	SessionID string
}

// CDPEval 在共享标签上执行白名单表达式，返回结果值。
func CDPEval(ctx context.Context, conn *Connection, tab CDPTab, expression string) (any, error) {
	if conn == nil {
		return nil, ErrBrowserUnavailable
	}
	params, err := EvalExpression(expression)
	if err != nil {
		return nil, err
	}
	out, err := cdpCall(ctx, conn, tab, "Runtime.evaluate", params)
	if err != nil {
		return nil, err
	}
	var evaluated CDPResult
	if err := json.Unmarshal(out, &evaluated); err != nil {
		return nil, fmt.Errorf("解析 Runtime.evaluate 结果失败: %w", err)
	}
	if len(evaluated.ExceptionDetails) > 0 {
		return nil, errors.New("Runtime.evaluate 返回异常")
	}
	return evaluated.Result.Value, nil
}

// CDPOuterHTML 读取元素的 outerHTML；nodeID 来自 DOM.getDocument。
func CDPOuterHTML(ctx context.Context, conn *Connection, tab CDPTab, nodeID int) (string, error) {
	params, err := json.Marshal(map[string]any{"nodeId": nodeID, "outerHTML": true})
	if err != nil {
		return "", err
	}
	out, err := cdpCall(ctx, conn, tab, "DOM.getOuterHTML", params)
	if err != nil {
		return "", err
	}
	var result struct {
		OuterHTML string `json:"outerHTML"`
	}
	if err := remarshal(out, &result); err != nil {
		return "", err
	}
	return result.OuterHTML, nil
}

// CDPNavigationHistory 读取导航历史条目；只返回当前 URL，不读取历史数据库。
func CDPNavigationHistory(ctx context.Context, conn *Connection, tab CDPTab) (string, error) {
	out, err := cdpCall(ctx, conn, tab, "Page.getNavigationHistory", nil)
	if err != nil {
		return "", err
	}
	var result struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			URL string `json:"url"`
		} `json:"entries"`
	}
	if err := remarshal(out, &result); err != nil {
		return "", err
	}
	if result.CurrentIndex < 0 || result.CurrentIndex >= len(result.Entries) {
		return "", errors.New("导航历史索引越界")
	}
	return result.Entries[result.CurrentIndex].URL, nil
}

// CDPScreenshot 仅作为人工证据采集；返回结果中的 base64 数据，由调用方落盘。
// 截图绝不作为任何数值指标来源。
func CDPScreenshot(ctx context.Context, conn *Connection, tab CDPTab, viewportOnly bool) (string, error) {
	params, err := json.Marshal(map[string]any{
		"format": "png", "captureBeyondViewport": !viewportOnly,
	})
	if err != nil {
		return "", err
	}
	out, err := cdpCall(ctx, conn, tab, "Page.captureScreenshot", params)
	if err != nil {
		return "", err
	}
	var result struct {
		Data string `json:"data"`
	}
	if err := remarshal(out, &result); err != nil {
		return "", err
	}
	return result.Data, nil
}

func cdpCall(ctx context.Context, conn *Connection, tab CDPTab, method string, params any) (json.RawMessage, error) {
	if !IsAllowedCDPMethod(method) {
		return nil, ErrCDPMethodNotAllowed
	}
	request := map[string]any{
		"tabId": tab.ID, "method": method, "params": params,
	}
	if tab.SessionID != "" {
		request["sessionId"] = tab.SessionID
	}
	var out json.RawMessage
	if err := conn.Request(ctx, "cdp", request, &out); err != nil {
		return nil, fmt.Errorf("CDP 调用 %s 失败: %w", method, err)
	}
	return out, nil
}

func remarshal(raw json.RawMessage, out any) error {
	if len(raw) == 0 {
		return errors.New("CDP 响应为空")
	}
	return json.Unmarshal(raw, out)
}
