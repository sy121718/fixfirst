package skills

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// RuleHit 是目标内容中命中的市场红线或 YMYL 规则。
type RuleHit struct {
	RuleID, Text, Reason string
	YMYL                 bool
}

// Rules 是按市场和行业选定的固定规则版本。
type Rules struct {
	reads []TextRead
	rules []compiledRule
}

// Reads 返回固定本轮规则的文件摘要与内容。
func (r Rules) Reads() []TextRead { return append([]TextRead(nil), r.reads...) }

type compiledRule struct {
	ID            string `json:"rule_id"`
	Scope         string `json:"scope"`
	Reason        string `json:"reason"`
	Pattern       string `json:"pattern"`
	Unless        string `json:"unless_document_contains"`
	Negated       bool   `json:"negation_exempt"`
	ymyl          bool
	match, unless *regexp2.Regexp
}

// LoadRules 从已验证的审核技能包读取并编译适用规则。
func LoadRules(pkg SkillPackage, market, industry string) (Rules, error) {
	if pkg.Name != "content-auditor" {
		return Rules{}, fmt.Errorf("市场规则必须来自 content-auditor")
	}
	files := []string{"common", "common-en", "ymyl-scope"}
	switch strings.ToUpper(strings.TrimSpace(market)) {
	case "AU", "NZ", "AE", "US":
		files = append(files, strings.ToUpper(strings.TrimSpace(market)))
	}
	var rules Rules
	for _, file := range files {
		read, err := pkg.ReadText("references/market-redlines/"+file+".json", "", 24<<10)
		if err != nil {
			return Rules{}, fmt.Errorf("读取规则 %s: %w", file, err)
		}
		if read.Truncated {
			return Rules{}, fmt.Errorf("规则 %s 超出读取上限", file)
		}
		var entries []compiledRule
		if file == "ymyl-scope" {
			var obj struct {
				Patterns []compiledRule `json:"patterns"`
			}
			err = json.Unmarshal([]byte(read.Content), &obj)
			entries = obj.Patterns
		} else {
			err = json.Unmarshal([]byte(read.Content), &entries)
		}
		if err != nil || len(entries) == 0 {
			return Rules{}, fmt.Errorf("无有效规则: %s", file)
		}
		for _, rule := range entries {
			rule.ymyl = file == "ymyl-scope"
			if !rule.ymyl && rule.Scope != "" && !strings.EqualFold(rule.Scope, industry) {
				continue
			}
			if rule.ID == "" || rule.Pattern == "" {
				return Rules{}, fmt.Errorf("规则缺少标识或表达式: %s", file)
			}
			rule.match, err = compileRule(rule.Pattern)
			if err == nil && rule.Unless != "" {
				rule.unless, err = compileRule(rule.Unless)
			}
			if err != nil {
				return Rules{}, fmt.Errorf("规则 %s: %w", rule.ID, err)
			}
			rules.rules = append(rules.rules, rule)
		}
		rules.reads = append(rules.reads, read)
	}
	return rules, nil
}

func compileRule(pattern string) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.IgnoreCase)
	if err == nil {
		re.MatchTimeout = 100 * time.Millisecond
	}
	return re, err
}

// Check 返回所有有效命中。规则执行失败时由调用方阻止审批。
func (r Rules) Check(text string) ([]RuleHit, error) {
	var out []RuleHit
	source := []rune(text)
	for _, rule := range r.rules {
		if rule.unless != nil {
			skip, err := rule.unless.MatchString(text)
			if err != nil {
				return nil, fmt.Errorf("规则 %s 执行失败: %w", rule.ID, err)
			}
			if skip {
				continue
			}
		}
		hit, err := rule.match.FindRunesMatch(source)
		for ; err == nil && hit != nil; hit, err = rule.match.FindNextMatch(hit) {
			if rule.Negated && negatedClause(source, hit.Index, hit.Index+hit.Length) {
				continue
			}
			out = append(out, RuleHit{RuleID: rule.ID, Text: hit.String(), Reason: rule.Reason, YMYL: rule.ymyl})
		}
		if err != nil {
			return nil, fmt.Errorf("规则 %s 执行失败: %w", rule.ID, err)
		}
	}
	return out, nil
}

var (
	negationPrefix = regexp.MustCompile(`(?i)\b(no|not|never|neither|nor|cannot|can't|aren't|isn't|wasn't|weren't|don't|doesn't|illegal\s+to|unlawful\s+to|prohibited|banned|against\s+claiming|warns?\s+against|prohibits?\s+claiming|without\s+claiming)\b`)
	negationSuffix = regexp.MustCompile(`(?i)^\s*(?:is|are|remains?)\s+(?:illegal|unlawful|banned|prohibited|not\s+allowed|not\s+legal)\b`)
	interrogative  = regexp.MustCompile(`(?i)^\s*(?:are|is|can|could|do|does|did|why|how|what|where|when|whether)\b`)
)

func negatedClause(text []rune, start, end int) bool {
	left, right := start, end
	for left > 0 && !strings.ContainsRune(".!?;\n", text[left-1]) {
		left--
	}
	for right < len(text) {
		right++
		if strings.ContainsRune(".!?\n", text[right-1]) {
			break
		}
	}
	clause := bytes.TrimSpace([]byte(string(text[left:right])))
	return bytes.HasSuffix(clause, []byte("?")) && interrogative.Match(clause) ||
		negationPrefix.MatchString(string(text[max(left, start-65):start])) ||
		negationSuffix.MatchString(string(text[end:min(right, end+45)]))
}
