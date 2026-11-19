package dshteam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const hidden = "PRIVATE-FIXTURE-MUST-NOT-BE-VISIBLE"

type obj = map[string]any

func sample() Fixture {
	return Fixture{"0.2.2-rc.4", "sdk", Member{"root", "demo-a", "lead"}, Member{"analysis", "demo-a", "inspect"}, Member{"review", "demo-b", "verify"}}
}

// 只在内存造公开的 JSON-RPC、日志、血缘结构，不创建会话、临时工作区或网络端点。
func transcript() []obj {
	s := sample()
	frames := []obj{{"jsonrpc": "2.0", "id": 1, "result": obj{"serverInfo": obj{"name": "deepseek-harness-sdk-runtime", "version": "0.0.1"}}}}
	notify := func(method string, params obj) {
		frames = append(frames, obj{"jsonrpc": "2.0", "method": method, "params": params})
	}
	seq := map[string]int{}
	event := func(id, kind string, data obj) {
		seq[id]++
		e := obj{"type": kind, "seq": seq[id], "time": 1700000000000 + seq[id], "data": data}
		if kind == "assistant/message" || kind == "tool/result" {
			e["surfaceOp"] = "append"
		}
		notify("session.event", obj{"sessionId": id, "event": e})
	}
	route := func(m Member) obj { return obj{"provider": m.Provider, "model": m.Model} }
	answer := func(m Member) {
		source := route(m)
		source["kind"], source["replayState"] = "model", hidden
		content := []obj{{"type": "reasoning", "text": hidden}, {"type": "text", "text": hidden}}
		data := obj{"turn": 1, "step": 1, "message": obj{"role": "assistant", "id": "answer", "source": source, "content": content}, "stream": []obj{{"type": "reasoning-chunks", "index": 0, "time0": 1700000000000, "dt": []int{0}, "texts": []string{hidden}}}, "privateReasoning": hidden}
		if m == s.Analyst {
			data["usage"] = obj{"inputTokens": 9, "outputTokens": 3}
		}
		event(m.SessionID, "assistant/message", data)
	}
	lead := s.Lead.SessionID
	event(lead, "team/mode", obj{"enabled": true})
	event(lead, "subagent/model-selection-policy", obj{"allowedModels": []obj{route(s.Analyst), route(s.Reviewer)}})
	tool := obj{"name": "subagent", "description": hidden, "parameters": obj{"type": "object", "properties": obj{"provider": obj{"type": "string"}, "model": obj{"type": "string"}}}}
	tools := []obj{tool, {"name": "team_task_create", "description": hidden, "parameters": obj{"type": "object"}}, {"name": "team_task_update", "description": hidden, "parameters": obj{"type": "object"}}}
	event(lead, "request/header", obj{"reason": "initial", "header": obj{"config": route(s.Lead), "tools": tools}})
	answer(s.Lead)
	for i, m := range []Member{s.Analyst, s.Reviewer} {
		id := []string{"task-1", "task-2"}[i]
		args := route(m)
		name := []string{"analyst", "reviewer"}[i]
		args["name"], args["description"], args["prompt"] = name, hidden, hidden
		encoded, err := json.Marshal(args)
		if err != nil {
			panic(err)
		}
		event(lead, "tool/call", obj{"turn": 1, "step": 1, "callId": "delegate-" + id, "name": "subagent", "arguments": string(encoded)})
		notify("subagent.started", obj{"parentSessionId": lead, "childSessionId": m.SessionID})
		msg := obj{"role": "tool", "id": "ack-" + id, "source": obj{"kind": "tool", "callId": "delegate-" + id}, "toolCallId": "delegate-" + id, "content": []obj{{"type": "text", "text": hidden}}}
		event(lead, "tool/result", obj{"turn": 1, "step": 1, "message": msg, "meta": obj{"kind": "activation", "name": name}})
		event(m.SessionID, "request/header", obj{"reason": "initial", "header": obj{"config": route(m), "tools": tools[2:]}})
		notify("session.status", obj{"sessionId": m.SessionID, "status": "running"})
		task := func(rev int, state, owner string) {
			t := obj{"id": id, "revision": rev, "status": state, "subject": hidden, "description": hidden, "blockedBy": []string{}, "writeScopes": []string{}}
			if owner != "" {
				t["ownerId"] = owner
			}
			event(lead, "team/task", obj{"version": 2, "teamId": lead, "task": t})
		}
		task(1, "pending", "")
		task(2, "in_progress", m.SessionID)
		answer(m)
		task(3, "completed", m.SessionID)
		notify("subagent.finished", obj{"parentSessionId": lead, "childSessionId": m.SessionID, "agentId": m.SessionID, "provider": "spawn", "status": "ok", "stopReason": "completed", "lastAssistantMessage": []obj{{"type": "text", "text": hidden}}})
	}
	event(lead, "turn/end", obj{"turn": 1, "reason": obj{"kind": "completed"}})
	notify("session.status", obj{"sessionId": lead, "status": "idle"})
	return frames
}

func wire(frames []obj) string {
	var b bytes.Buffer
	for _, f := range frames {
		if err := json.NewEncoder(&b).Encode(f); err != nil {
			panic(err)
		}
	}
	return b.String()
}

func TestDocumentedContract(t *testing.T) {
	frames := transcript()
	// 全运行时广播中无关 Session 的数据不是本次分析证据。
	frames = append(frames, obj{"jsonrpc": "2.0", "method": "session.event", "params": obj{"sessionId": "unrelated", "event": obj{"type": "team/task", "data": hidden}}})
	var out bytes.Buffer
	events, err := CheckFixture(t.Context(), sample(), bytes.NewReader([]byte(wire(frames))), &out)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(events)
	if err != nil || bytes.Contains(b, []byte(hidden)) || bytes.Contains(b, []byte("unrelated")) || strings.Contains(out.String(), hidden) {
		t.Fatalf("泄露或不可序列化的结果：%v", err)
	}
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), `"method":"initialize"`) || !strings.Contains(out.String(), `"approvalRequests":true`) {
		t.Fatal("只应写入一次拒绝外部权限的握手")
	}
	var replies, completed, requests, results int
	for _, e := range events {
		if e.Kind == "assistant/message" {
			replies++
			if e.SessionID == sample().Analyst.SessionID {
				if e.InputTokens == nil || *e.InputTokens != 9 || e.OutputTokens == nil || *e.OutputTokens != 3 {
					t.Fatal("缺报量")
				}
			} else if e.InputTokens != nil || e.OutputTokens != nil {
				t.Fatal("不应虚构用量")
			}
		}
		if e.Tool == "subagent" && e.Kind == "tool/call" && e.State == "requested" {
			requests++
		}
		if e.Tool == "subagent" && e.Kind == "tool/result" && e.State == "accepted" {
			results++
		}
		if e.Kind == "team/task" && e.State == "completed" {
			completed++
		}
	}
	if replies != 3 || completed != 2 || requests != 2 || results != 2 {
		t.Fatalf("夹具中的角色/任务/委派请求/回执不符：%d/%d/%d/%d", replies, completed, requests, results)
	}
}

func TestFailClosed(t *testing.T) {
	s := sample()
	good := wire(transcript())
	for _, tc := range []struct{ name, old, replacement string }{
		{"ACP 身份", "deepseek-harness-sdk-runtime", "acp"},
		{"不能把发行版本当作协议版本", `"version":"0.0.1"`, `"version":"0.2.2-rc.4"`},
		{"伪握手能力", `"enabled":true`, `"capabilities":{"team":true,"modelSelection":true}`},
		{"Team 关闭", `"enabled":true`, `"enabled":false`},
		{"无子级 schema", `"provider":{"type":"string"}`, `"other":{"type":"string"}`},
		{"遗漏授权", `{"model":"verify","provider":"demo-b"}`, `{"model":"verify","provider":"demo-a"}`},
		{"未明确来源", `"kind":"model"`, `"kind":"other"`},
		{"未授权的成员实际模型", `"kind":"model","model":"verify"`, `"kind":"model","model":"inspect"`},
		{"未见任务板", `"type":"team/task"`, `"type":"team/member"`},
		{"只有请求没有准入回执", `"type":"tool/result"`, `"type":"fixture/ignored"`},
		{"回执不匹配", `"toolCallId":"delegate-task-2"`, `"toolCallId":"delegate-task-1"`},
		{"委派失败", `"role":"tool"`, `"isError":true,"role":"tool"`},
		{"成员委派到错误角色", `"kind":"activation","name":"reviewer"`, `"kind":"activation","name":"analyst"`},
		{"未完成整个观察区间", `"status":"idle"`, `"status":"running"`},
		{"已中断的输出", `"privateReasoning":`, `"interrupted":true,"privateReasoning":`},
		{"其他团队", `"teamId":"root"`, `"teamId":"unrelated"`},
		{"根不是直接创建者", `"parentSessionId":"root"`, `"parentSessionId":"unrelated"`},
		{"子成员拒绝", `"stopReason":"completed"`, `"stopReason":"refusal"`},
		{"取消", `"stopReason":"completed"`, `"stopReason":"aborted"`},
		{"不安全工具 schema", `"name":"subagent"`, `"name":"shell"`},
		{"重复字段", `"enabled":true`, `"enabled":false,"enabled":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := strings.ReplaceAll(good, tc.old, tc.replacement)
			if bad == good {
				t.Fatal("测试没有改变夹具")
			}
			if got, err := CheckFixture(t.Context(), s, bytes.NewReader([]byte(bad)), new(bytes.Buffer)); err == nil || got != nil {
				t.Fatalf("未拒绝：%v", err)
			}
		})
	}
	old, unknown, acp, minimal, missing, fallback := s, s, s, s, s, s
	old.Version, unknown.Version, acp.Profile, minimal.Profile, missing.Reviewer.Provider = "0.1.5-rc.2", "0.2.2-rc.5", "acp", "sdk-minimal", ""
	fallback.Reviewer.Provider, fallback.Reviewer.Model = s.Analyst.Provider, s.Analyst.Model
	for _, f := range []Fixture{old, unknown, acp, minimal, missing, fallback} {
		var out bytes.Buffer
		if _, err := CheckFixture(t.Context(), f, bytes.NewReader([]byte(good)), &out); err == nil || out.Len() != 0 {
			t.Fatal("元数据或授权不足时不应握手")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer
	if _, err := CheckFixture(ctx, s, bytes.NewReader([]byte(good)), &out); !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatal("取消后不应继续预检")
	}
}

func TestWireBoundsAndCancellation(t *testing.T) {
	good := wire(transcript())
	for name, bad := range map[string]string{
		"非完整换行帧":     strings.TrimSuffix(good, "\n"),
		"重复响应":       good + strings.SplitN(good, "\n", 2)[0] + "\n",
		"返回不可信错误载荷":  `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"` + hidden + `"}}` + "\n",
		"RPC 消息形状冲突": strings.Replace(good, `"id":1`, `"id":1,"error":null`, 1),
		"错误协议版本":     strings.Replace(good, `"jsonrpc":"2.0"`, `"jsonrpc":"1.0"`, 1),
		"超长单帧":       good + strings.Repeat(" ", 1<<16) + "\n",
		"超长输入":       strings.Repeat(" ", (1<<20)+1),
		"超出帧数":       good + strings.Repeat(`{"jsonrpc":"2.0","method":"session.status","params":{"sessionId":"unrelated","status":"idle"}}`+"\n", 256),
		"截断时已有部分事实":  good[:len(good)/2],
		"运行时撤回问题":    good + `{"jsonrpc":"2.0","method":"user-question.cancelled","params":{"sessionId":"root","requestId":"decision"}}` + "\n",
		"失败后迟到的成功":   strings.Replace(good, `"enabled":true`, `"enabled":false`, 1) + good,
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			e, err := CheckFixture(t.Context(), sample(), bytes.NewReader([]byte(bad)), &out)
			if err == nil || e != nil || strings.Contains(err.Error(), hidden) || strings.Contains(out.String(), hidden) {
				t.Fatal("应丢弃该批数据，不泄露原始错误或部分事件")
			}
		})
	}
}

func TestRequestsAreNeverExecuted(t *testing.T) {
	for _, tc := range []struct{ method, want string }{{"approval/request", `"outcome":"rejected"`}, {"user-question/ask", `"cancelled":true`}, {"team/run", `-32601`}, {"tools/call", `-32601`}} {
		var out bytes.Buffer
		frames := transcript()
		frames = append(frames[:1], obj{"jsonrpc": "2.0", "id": 2, "method": tc.method, "params": obj{"sessionId": "root", "toolName": "shell", "reason": hidden}})
		if events, err := CheckFixture(t.Context(), sample(), bytes.NewReader([]byte(wire(frames))), &out); err == nil || events != nil {
			t.Fatalf("接受了 %s", tc.method)
		}
		if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), hidden) || strings.Contains(out.String(), "allowed-once") {
			t.Fatalf("错误的拒绝应答 %s", tc.method)
		}
	}
	for _, kind := range []string{"tool/call", "tool/ptc-dispatch-start", "approval/decided"} {
		frames := transcript()
		frames = append(frames, obj{"jsonrpc": "2.0", "method": "session.event", "params": obj{"sessionId": "root", "event": obj{"type": kind, "seq": 100, "time": 1710000000000, "data": obj{"name": "shell", "arguments": hidden, "outcome": "allowed-once"}}}})
		if _, err := CheckFixture(t.Context(), sample(), bytes.NewReader([]byte(wire(frames))), new(bytes.Buffer)); err == nil {
			t.Fatalf("接受了不可信的 %s", kind)
		}
	}
}
