package dshteam

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
)

// 该版本的 packages/sdk/protocol 和 docs/persistence-catalog 区分 RPC、日志和模型请求。
// 被动观察这些记录不能创建团队，也不能让真实的 sdk profile 变成 SEO 沙箱。
type memberSeen struct {
	Member
	started, delegated, answered, finished bool
	tools                                  map[string]bool
	lastSeq                                int64
}

type callObservation struct {
	tool, member string
	accepted     bool
}

type observation struct {
	spec                       Fixture
	members                    map[string]*memberSeen
	mode, schema, policy, idle bool
	// DSH 的工具关联号不是 SDK 请求号；只用于内存配对，从不返回给 UI。
	calls  map[[2]string]callObservation
	tasks  map[string]Event
	events []Event
}

func newObservation(s Fixture) *observation {
	o := &observation{spec: s, members: map[string]*memberSeen{}, tasks: map[string]Event{}, calls: map[[2]string]callObservation{}}
	for _, m := range [...]Member{s.Lead, s.Analyst, s.Reviewer} {
		o.members[m.SessionID] = &memberSeen{Member: m, started: m == s.Lead, lastSeq: -1}
	}
	return o
}

func (o *observation) complete() bool {
	if !o.mode || !o.schema || !o.policy || !o.idle || !o.members[o.spec.Lead.SessionID].answered {
		return false
	}
	for _, call := range o.calls {
		if !call.accepted {
			return false
		}
	}
	for _, m := range [...]Member{o.spec.Analyst, o.spec.Reviewer} {
		delivered := false
		for _, task := range o.tasks {
			if task.OwnerID == m.SessionID && task.State == "completed" {
				delivered = true
				break
			}
		}
		if !delivered || !o.members[m.SessionID].finished {
			return false
		}
	}
	return true
}

func (o *observation) notify(method string, params jsontext.Value) error {
	var p struct {
		SessionID string         `json:"sessionId"`
		Parent    string         `json:"parentSessionId"`
		Child     string         `json:"childSessionId"`
		Agent     string         `json:"agentId"`
		Status    string         `json:"status"`
		Stop      string         `json:"stopReason"`
		Provider  string         `json:"provider"`
		Event     jsontext.Value `json:"event"`
	}
	if json.Unmarshal(params, &p) != nil {
		return errWire
	}
	if method == "subagent.started" || method == "subagent.finished" {
		m := o.members[p.Child]
		// 运行时会广播其他根会话树；越过已授权根边界的连接则必须拒绝。
		if m == nil && o.members[p.Parent] == nil {
			return nil
		}
		if p.Parent != o.spec.Lead.SessionID || m == nil || m.Member == o.spec.Lead || !o.mode || !o.schema || !o.policy || !m.delegated {
			return errEvidence
		}
		e := Event{Kind: method, SessionID: m.SessionID, ParentID: o.spec.Lead.SessionID}
		if method == "subagent.started" {
			if m.started {
				return errEvidence
			}
			m.started = true
		} else {
			// provider 是委派后端，不是 LLM 提供方；拒绝/中止/截断不能算成功。
			if !m.started || !m.answered || m.finished || p.Agent != p.Child || p.Provider != "spawn" || p.Status != "ok" || p.Stop != "completed" {
				return errPermission
			}
			m.finished = true
			e.State = "completed"
		}
		o.events = append(o.events, e)
		return nil
	}
	if method != "session.event" && method != "session.status" && method != "user-question.cancelled" {
		return errWire
	}
	if p.SessionID == "" {
		return errWire
	}
	m := o.members[p.SessionID]
	if m == nil {
		return nil
	}
	if method == "user-question.cancelled" {
		return context.Canceled
	}
	if !m.started {
		return errEvidence
	}
	if method == "session.status" {
		if p.Status != "idle" && p.Status != "running" {
			return errWire
		}
		if m.Member == o.spec.Lead {
			o.idle = p.Status == "idle"
		}
		o.events = append(o.events, Event{Kind: method, SessionID: m.SessionID, State: p.Status})
		return nil
	}
	var log struct {
		Type string         `json:"type"`
		Seq  *int64         `json:"seq"`
		Time *int64         `json:"time"`
		Data jsontext.Value `json:"data"`
	}
	if json.Unmarshal(p.Event, &log) != nil || log.Type == "" || !safeNumber(log.Seq) || !safeNumber(log.Time) || *log.Seq <= m.lastSeq || log.Data.Kind() != '{' {
		return errWire
	}
	m.lastSeq = *log.Seq
	e := Event{Kind: log.Type, SessionID: m.SessionID, Seq: log.Seq, Time: log.Time}
	if err := o.project(m, &e, log.Data); err != nil {
		return err
	}
	if e.Kind != "" {
		o.events = append(o.events, e)
	}
	return nil
}

func safeNumber(v *int64) bool { return v != nil && *v >= 0 && *v < 1<<53 }

func (o *observation) project(m *memberSeen, e *Event, data jsontext.Value) error {
	lead := m.Member == o.spec.Lead
	switch e.Kind {
	case "team/mode":
		var d struct {
			Enabled bool `json:"enabled"`
		}
		if !lead || json.Unmarshal(data, &d) != nil || !d.Enabled {
			return errEvidence
		}
		o.mode = true
		e.State = "enabled"
	case "subagent/model-selection-policy":
		var d struct {
			Routes []route `json:"allowedModels"`
		}
		a, b := o.spec.Analyst.route(), o.spec.Reviewer.route()
		if json.Unmarshal(data, &d) != nil || len(d.Routes) != 2 || !(d.Routes[0] == a && d.Routes[1] == b || d.Routes[0] == b && d.Routes[1] == a) {
			return errEvidence
		}
		if lead {
			o.policy = true
		}
		e.State = "exact-routes"
	case "request/header":
		if err := o.header(m, data); err != nil {
			return err
		}
		e.Provider, e.Model = m.Provider, m.Model
	case "model/selection", "request/context":
		var r route
		if json.Unmarshal(data, &r) != nil || r != m.route() {
			return errEvidence
		}
		e.Provider, e.Model = m.Provider, m.Model
	case "team/task":
		return o.task(m, e, data)
	case "tool/call":
		return o.toolCall(m, e, data)
	case "tool/result":
		return o.toolResult(m, e, data)
	case "assistant/message":
		var d struct {
			Interrupted bool `json:"interrupted"`
			Message     struct {
				Role   string `json:"role"`
				Source struct {
					route
					Kind string `json:"kind"`
				} `json:"source"`
			} `json:"message"`
			Usage *struct {
				In  *int64 `json:"inputTokens"`
				Out *int64 `json:"outputTokens"`
			} `json:"usage"`
		}
		if m.tools == nil || !o.mode || !o.policy || !o.schema || json.Unmarshal(data, &d) != nil || m.finished || d.Interrupted || d.Message.Role != "assistant" || d.Message.Source.Kind != "model" || d.Message.Source.route != m.route() {
			return errEvidence
		}
		if d.Usage != nil {
			if !safeNumber(d.Usage.In) || !safeNumber(d.Usage.Out) {
				return errWire
			}
			e.InputTokens, e.OutputTokens = d.Usage.In, d.Usage.Out
		}
		e.Provider, e.Model = m.Provider, m.Model
		m.answered = true
	case "turn/end":
		var d struct {
			Reason struct {
				Kind string `json:"kind"`
			} `json:"reason"`
		}
		if json.Unmarshal(data, &d) != nil || d.Reason.Kind != "completed" {
			return errPermission
		}
		e.State = "completed"
	case "approval/asked", "approval/decided", "approval/policy", "permission/preset", "tool/ptc-dispatch", "tool/ptc-dispatch-start":
		return errPermission
	default:
		// 未识别的日志、文本、流式私有推理与工具输出都不是可展示事实。
		e.Kind = ""
	}
	return nil
}

func (o *observation) header(m *memberSeen, data jsontext.Value) error {
	var d struct {
		Header struct {
			Config route `json:"config"`
			Tools  []struct {
				Name   string `json:"name"`
				Params struct {
					Type       string `json:"type"`
					Properties map[string]struct {
						Type string `json:"type"`
					} `json:"properties"`
				} `json:"parameters"`
			} `json:"tools"`
		} `json:"header"`
	}
	if json.Unmarshal(data, &d) != nil || d.Header.Config != m.route() {
		return errEvidence
	}
	tools := make(map[string]bool)
	for _, t := range d.Header.Tools {
		if tools[t.Name] || t.Params.Type != "object" {
			return errEvidence
		}
		switch t.Name {
		case "subagent":
			if m.Member != o.spec.Lead || t.Params.Properties["provider"].Type != "string" || t.Params.Properties["model"].Type != "string" {
				return errEvidence
			}
		case "team_task_create", "team_task_update", "team_task_get", "team_task_list":
		default:
			return errPermission
		}
		tools[t.Name] = true
	}
	if m.Member == o.spec.Lead {
		if !tools["subagent"] || !tools["team_task_create"] || !tools["team_task_update"] {
			return errEvidence
		}
		o.schema = true
	}
	m.tools = tools
	return nil
}

// 只观察文档化的模型工具请求，不构造 team/* RPC，也不把 tool/call 当成已执行。
func (o *observation) toolCall(m *memberSeen, e *Event, data jsontext.Value) error {
	var d struct {
		Name string `json:"name"`
		Args string `json:"arguments"`
		ID   string `json:"callId"`
	}
	if json.Unmarshal(data, &d) != nil || !o.mode || !o.policy || !o.schema || !m.tools[d.Name] || m.finished || !fixtureLabel.MatchString(d.ID) {
		return errEvidence
	}
	key := [2]string{m.SessionID, d.ID}
	if _, exists := o.calls[key]; exists {
		return errWire
	}
	var expectedName string
	switch d.Name {
	case "subagent":
		var args struct {
			route
			Name        string `json:"name"`
			Prompt      string `json:"prompt"`
			Description string `json:"description"`
		}
		if m.Member != o.spec.Lead || json.Unmarshal([]byte(d.Args), &args, json.RejectUnknownMembers(true)) != nil {
			return errPermission
		}
		var child Member
		switch args.Name {
		case "analyst":
			child = o.spec.Analyst
		case "reviewer":
			child = o.spec.Reviewer
		default:
			return errEvidence
		}
		if args.route != child.route() || args.Description == "" || args.Prompt == "" || o.members[child.SessionID].delegated {
			return errEvidence
		}
		o.members[child.SessionID].delegated = true
		expectedName = args.Name
	case "team_task_create", "team_task_update", "team_task_get", "team_task_list":
	default:
		return errPermission
	}
	o.calls[key] = callObservation{tool: d.Name, member: expectedName}
	e.State = "requested"
	e.Tool = d.Name
	return nil
}

// 准入回执只说明相应工具返回，不能代替成员生命周期、实际模型来源或任务交付。
func (o *observation) toolResult(m *memberSeen, e *Event, data jsontext.Value) error {
	var d struct {
		Message struct {
			Role   string `json:"role"`
			ID     string `json:"toolCallId"`
			Failed bool   `json:"isError"`
			Source struct {
				Kind string `json:"kind"`
				ID   string `json:"callId"`
			} `json:"source"`
		} `json:"message"`
		Meta jsontext.Value `json:"meta"`
	}
	if json.Unmarshal(data, &d) != nil || m.finished || d.Message.Failed || d.Message.Role != "tool" || d.Message.Source.Kind != "tool" || d.Message.Source.ID != d.Message.ID {
		return errPermission
	}
	key := [2]string{m.SessionID, d.Message.ID}
	call, ok := o.calls[key]
	if !ok || call.accepted {
		return errEvidence
	}
	if call.tool == "subagent" {
		var meta struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		}
		if json.Unmarshal(d.Meta, &meta) != nil || meta.Kind != "activation" || meta.Name != call.member {
			return errEvidence
		}
	}
	call.accepted = true
	o.calls[key] = call
	e.Tool, e.State = call.tool, "accepted"
	return nil
}

var taskID = regexp.MustCompile(`^task-[1-9][0-9]{0,14}$`)

func (o *observation) task(m *memberSeen, e *Event, data jsontext.Value) error {
	var d struct {
		Version int    `json:"version"`
		TeamID  string `json:"teamId"`
		Task    struct {
			ID       string `json:"id"`
			Owner    string `json:"ownerId"`
			Revision int64  `json:"revision"`
			Status   string `json:"status"`
		} `json:"task"`
	}
	if !o.mode || m.Member != o.spec.Lead || json.Unmarshal(data, &d) != nil || d.Version != 2 || d.TeamID != m.SessionID || !taskID.MatchString(d.Task.ID) {
		return errEvidence
	}
	t := d.Task
	prior := o.tasks[t.ID]
	owner := o.members[t.Owner]
	if t.Revision != prior.Revision+1 || (t.Owner != "" && (owner == nil || !owner.started)) {
		return errEvidence
	}
	switch t.Status {
	case "pending", "deleted":
	case "in_progress":
		if owner == nil {
			return errEvidence
		}
	case "completed":
		if owner == nil || prior.State != "in_progress" || prior.OwnerID != t.Owner {
			return errEvidence
		}
	default:
		return errEvidence
	}
	e.TaskID, e.OwnerID, e.Revision, e.State = t.ID, t.Owner, t.Revision, t.Status
	o.tasks[t.ID] = *e
	return nil
}
