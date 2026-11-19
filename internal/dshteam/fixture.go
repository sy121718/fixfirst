package dshteam

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"regexp"
	"strconv"
)

// Member 是夹具宿主预先指定的会话和精确路由，不从对端的发现目录或自报能力生成。
type Member struct{ SessionID, Provider, Model string }

// Fixture 指定发行版本、标准 profile 和一名负责人、两名独立成员的预期路由；仅用于内存验约。
type Fixture struct {
	Version, Profile        string
	Lead, Analyst, Reviewer Member
}

// Event 是白名单投影。没有日志序号/时间的 SDK 通知不补造元数据，没有用量则保留 nil。
// 不包含模型文本、思维链、任务描述、工具参数、原始载荷，也不作为运行或审阅批准。
type Event struct {
	Kind, SessionID, ParentID, State string
	Provider, Model                  string
	TaskID, OwnerID, Tool            string
	Revision                         int64
	Seq, Time                        *int64
	InputTokens, OutputTokens        *int64
}

var (
	errSpec       = errors.New("仅支持 0.2.2-rc.4 标准 sdk 的独立成员路由夹具")
	errWire       = errors.New("SDK 夹具帧无效、越界或身份不匹配")
	errEvidence   = errors.New("缺少或冲突的根会话 Team、共享任务、子模型选择或成员来源证据")
	errPermission = errors.New("拒绝外部权限、工具请求或非正常结束；未执行任何操作")
	fixtureLabel  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
)

type route struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (m Member) route() route { return route{m.Provider, m.Model} }

func (s Fixture) valid() bool {
	if s.Version != release || s.Profile != "sdk" || s.Lead.SessionID == s.Analyst.SessionID || s.Lead.SessionID == s.Reviewer.SessionID || s.Analyst.SessionID == s.Reviewer.SessionID || s.Analyst.route() == s.Reviewer.route() {
		return false
	}
	for _, m := range [...]Member{s.Lead, s.Analyst, s.Reviewer} {
		if !fixtureLabel.MatchString(m.SessionID) || !fixtureLabel.MatchString(m.Provider) || !fixtureLabel.MatchString(m.Model) {
			return false
		}
	}
	return true
}

type frame struct {
	RPC    string         `json:"jsonrpc"`
	ID     jsontext.Value `json:"id"`
	Method jsontext.Value `json:"method"`
	Params jsontext.Value `json:"params"`
	Result jsontext.Value `json:"result"`
	Error  jsontext.Value `json:"error"`
}

// CheckFixture 按 DSH 0.2.2-rc.4 的公开 SDK 与持久事件契约校验一段有限的假 stdio。
// 两端必须为独占的内存对象。它只写 initialize 或拒绝应答，不写提示词、不处理本站数据。
// 成功仅表示夹具所含事实相符，绝非真实团队/隔离证明；失败不发布部分证据，不重试。
func CheckFixture(ctx context.Context, spec Fixture, in *bytes.Reader, out *bytes.Buffer) ([]Event, error) {
	if ctx == nil || in == nil || out == nil || out.Len() != 0 || !spec.valid() {
		return nil, errSpec
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Len() == 0 || in.Len() > 1<<20 {
		return nil, errWire
	}
	// cwd 是夹具协议值，不创建、不解析，不交给任何进程。发行版本不从 serverInfo 推导。
	params := map[string]any{"cwd": "/fixture/seo", "provider": spec.Lead.Provider, "model": spec.Lead.Model, "approvalRequests": true, "capabilities": map[string]bool{"userQuestions": true}}
	init, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": params})
	if err != nil {
		return nil, errWire
	}
	out.Write(init)
	out.WriteByte('\n')
	state := newObservation(spec)
	r := bufio.NewReaderSize(in, 64<<10)
	initialized := false
	for n := 0; r.Buffered() > 0 || in.Len() > 0; n++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := r.ReadSlice('\n')
		var f frame
		if n >= 256 || err != nil || json.Unmarshal(line, &f) != nil || f.RPC != "2.0" {
			return nil, errWire
		}
		if f.Method == nil {
			var result struct {
				Server struct {
					Name    string `json:"name"`
					Version string `json:"version"`
				} `json:"serverInfo"`
			}
			if initialized || string(f.ID) != "1" || f.Error != nil || f.Params != nil || json.Unmarshal(f.Result, &result) != nil || result.Server.Name != "deepseek-harness-sdk-runtime" || result.Server.Version != "0.0.1" {
				return nil, errWire
			}
			initialized = true
			continue
		}
		var method string
		if json.Unmarshal(f.Method, &method) != nil || method == "" || f.Params.Kind() != '{' || f.Result != nil || f.Error != nil {
			return nil, errWire
		}
		if f.ID != nil {
			return nil, rejectRequest(out, f.ID, method)
		}
		if !initialized {
			return nil, errWire
		}
		if err := state.notify(method, f.Params); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !initialized || !state.complete() {
		return nil, errEvidence
	}
	return state.events, nil
}

// 仅回送可验证的数值关联号；不会把远端的任意字符串、错误 data 或请求参数复制到输出。
func rejectRequest(out *bytes.Buffer, raw jsontext.Value, method string) error {
	id, err := strconv.ParseUint(string(raw), 10, 53)
	if err != nil {
		return errWire
	}
	const prefix = `{"jsonrpc":"2.0","id":`
	out.WriteString(prefix + strconv.FormatUint(id, 10))
	switch method {
	case "approval/request":
		out.WriteString(",\"result\":{\"outcome\":\"rejected\"}}\n")
	case "user-question/ask":
		out.WriteString(",\"result\":{\"cancelled\":true}}\n")
		return context.Canceled
	default:
		out.WriteString(",\"error\":{\"code\":-32601,\"message\":\"Method not found\"}}\n")
	}
	return errPermission
}
