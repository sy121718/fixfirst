package sitefile

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/providers/google"
)

func demoSearchKey() SearchKey {
	return SearchKey{WorkspaceID: 19, Account: "demo-grant", Site: "https://demo.invalid/Docs/", Start: "2026-03-01", End: "2026-03-07", Dimension: "query"}
}

func openSearchTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSearchCacheScopeRangeAndAtomicity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	db := openSearchTestDB(t, path)
	key := demoSearchKey()
	key.FilterDimension, key.Filter = "page", "https://demo.invalid/Docs/X?q=a|b"
	if _, ok, err := CachedSearch(ctx, db, key); ok || err != nil {
		t.Fatalf("空库: ok=%v err=%v", ok, err)
	}
	at := time.Date(2026, 3, 11, 19, 0, 0, 123, time.UTC)
	zero := 0.0
	expected := SearchSnapshot{Start: key.Start, End: key.End, FetchedAt: at, Rows: []SearchRow{{Value: "demo-zero", Clicks: &zero}}, Note: "测试覆盖说明"}
	if _, err := PublishSearch(ctx, db, key, expected); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openSearchTestDB(t, path)
	check := func(key SearchKey, want SearchSnapshot) {
		t.Helper()
		got, ok, err := CachedSearch(ctx, db, key)
		if err != nil || !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("快照不匹配: got=%+v ok=%v err=%v", got, ok, err)
		}
	}
	check(key, expected)
	for _, change := range []func(*SearchKey){
		func(k *SearchKey) { k.WorkspaceID++ }, func(k *SearchKey) { k.Account = "other" },
		func(k *SearchKey) { k.Site = "sc-domain:demo.invalid" }, func(k *SearchKey) { k.Site = "https://demo.invalid/docs/" },
		func(k *SearchKey) { k.Filter += " " }, func(k *SearchKey) { k.FilterDimension, k.Filter = "", "" },
		func(k *SearchKey) { k.Dimension, k.FilterDimension = "page", "query" }, func(k *SearchKey) { k.Start = "2026-02-08" },
		func(k *SearchKey) { k.Start, k.End = "2026-02-28", "2026-03-06" },
	} {
		other := key
		change(&other)
		if _, ok, err := CachedSearch(ctx, db, other); ok || err != nil {
			t.Fatalf("串入其他键: %+v ok=%v err=%v", other, ok, err)
		}
	}
	// 同一天先发后到的响应不会覆盖已经发布的新一代；日期窗口不同也不能混标。
	late := expected
	late.FetchedAt, late.Rows = at.Add(-time.Minute), nil
	got, err := PublishSearch(ctx, db, key, late)
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("迟到响应覆盖了快照: %+v, %v", got, err)
	}
	next := key
	next.Start, next.End = "2026-03-02", "2026-03-08"
	check(next, expected)
	if _, err := PublishSearch(ctx, db, next, expected); err == nil {
		t.Fatal("允许把旧窗口标成新窗口")
	}
	partial := SearchSnapshot{Start: next.Start, End: next.End, FetchedAt: at.Add(time.Hour), Rows: []SearchRow{{Value: "demo-partial"}}, Partial: true}
	if _, err := PublishSearch(ctx, db, next, partial); err != nil {
		t.Fatal(err)
	}
	check(next, expected)
	// 从未有完整结果的属性可以回看标明截断的行，之后的真实空结果也能正常发布。
	other := next
	other.Site = "sc-domain:other.invalid"
	if _, err := PublishSearch(ctx, db, other, partial); err != nil {
		t.Fatal(err)
	}
	check(other, partial)
	empty := partial
	empty.Partial, empty.Rows, empty.FetchedAt = false, nil, at.Add(2*time.Hour)
	if _, err := PublishSearch(ctx, db, other, empty); err != nil {
		t.Fatal(err)
	}
	check(other, empty)
	// 本机写入失败也不能留下半份新快照。
	if _, err := db.Exec(`CREATE TRIGGER fail_search_update BEFORE UPDATE ON site_search_snapshots BEGIN SELECT RAISE(ABORT, 'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	bad := expected
	bad.FetchedAt, bad.Rows = at.Add(time.Minute), nil
	if _, err := PublishSearch(ctx, db, key, bad); err == nil {
		t.Fatal("未报告模拟的数据库错误")
	}
	check(key, expected)
}

type searchFixtureTransport func(*http.Request) (*http.Response, error)

func (f searchFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type searchFixtureToken struct{ calls int }

func (s *searchFixtureToken) AccessToken(context.Context, int64) (string, error) {
	s.calls++
	return "synthetic-bearer", nil
}
func (*searchFixtureToken) Refresh(context.Context, int64) error {
	return fmt.Errorf("不应刷新测试令牌")
}

type detailBody struct {
	StartDate             string
	EndDate               string
	Type                  string
	DataState             string
	Dimensions            []string
	RowLimit              int
	StartRow              int
	DimensionFilterGroups []struct {
		GroupType string
		Filters   []struct{ Dimension, Operator, Expression string }
	}
}

// 只在内存里生成虚构行，不打开端口；断言每批确实发往同一个完整属性和日期窗口。
func fixtureDetailProvider(t *testing.T, key SearchKey, size int, page func(detailBody) string) (*google.GSC, *searchFixtureToken) {
	t.Helper()
	tokens := &searchFixtureToken{}
	g := google.NewGSC(google.GSCConfig{TokenStore: tokens, PageSize: size, HTTP: &http.Client{Transport: searchFixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/webmasters/v3/sites/"+url.PathEscape(key.Site)+"/searchAnalytics/query" || r.Header.Get("Authorization") != "Bearer synthetic-bearer" {
			t.Fatal("请求未使用选定属性和固定测试授权")
		}
		var b detailBody
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if b.StartDate != key.Start || b.EndDate != key.End || b.Type != "web" || b.DataState != "final" || !reflect.DeepEqual(b.Dimensions, []string{key.Dimension}) {
			t.Fatalf("日期或维度不一致: %+v", b)
		}
		if key.FilterDimension == "" {
			if len(b.DimensionFilterGroups) != 0 {
				t.Fatal("未筛选的请求带有过滤组")
			}
		} else {
			if len(b.DimensionFilterGroups) != 1 || b.DimensionFilterGroups[0].GroupType != "and" || len(b.DimensionFilterGroups[0].Filters) != 1 {
				t.Fatal("缺少上游精确过滤组")
			}
			f := b.DimensionFilterGroups[0].Filters[0]
			if f.Dimension != key.FilterDimension || f.Operator != "equals" || f.Expression != key.Filter {
				t.Fatalf("错误过滤条件: %+v", f)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(page(b)))}, nil
	})}})
	return g, tokens
}

func detailFixtureRows(start, count int) string {
	var b strings.Builder
	b.WriteString(`{"rows":[`)
	for i := 0; i < count; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"keys":["fixture-%05d"],"clicks":0,"impressions":12}`, start+i)
	}
	b.WriteString(`]}`)
	return b.String()
}

func TestSearchPagesUseRawOffsetsAndExactDrilldown(t *testing.T) {
	for _, dimension := range []string{"page", "query"} {
		t.Run(dimension, func(t *testing.T) {
			key := demoSearchKey()
			key.Dimension, key.FilterDimension, key.Filter = dimension, "page", "https://demo.invalid/Docs/A?Q=One%20Two"
			if dimension == "page" {
				key.FilterDimension, key.Filter = "query", " Exact | 词 "
			}
			var offsets []int
			g, tokens := fixtureDetailProvider(t, key, 100, func(b detailBody) string {
				offsets = append(offsets, b.StartRow)
				if b.RowLimit != 100 {
					t.Fatalf("批大小: %d", b.RowLimit)
				}
				switch b.StartRow {
				case 0:
					return detailFixtureRows(0, 100)
				case 100:
					return detailFixtureRows(99, 100) // 第 99 个值与上批重复。
				case 200:
					return detailFixtureRows(199, 2)
				default:
					t.Fatalf("短页后意外请求: %d", b.StartRow)
					return ""
				}
			})
			snap, err := CollectSearch(context.Background(), g, contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: key.WorkspaceID, SiteID: 34}, key, time.Now())
			if err != nil || !reflect.DeepEqual(offsets, []int{0, 100, 200}) || snap.Partial || len(snap.Rows) != 201 || tokens.calls != 1 {
				t.Fatalf("翻页结果: rows=%d partial=%v offsets=%v tokens=%d err=%v", len(snap.Rows), snap.Partial, offsets, tokens.calls, err)
			}
			row := snap.Rows[100]
			if row.Value != "fixture-00100" || row.Clicks == nil || *row.Clicks != 0 || row.Position != nil || row.CTR != nil || snap.Start != key.Start || snap.End != key.End || snap.Note == "" {
				t.Fatalf("未保留第 101 项、缺失字段或实际范围: %+v", row)
			}
		})
	}
}

func TestSearchDetailLimitProbesOneRow(t *testing.T) {
	for _, over := range []bool{false, true} {
		t.Run(fmt.Sprint(over), func(t *testing.T) {
			key := demoSearchKey()
			next, calls := 0, 0
			g, _ := fixtureDetailProvider(t, key, 1000, func(b detailBody) string {
				calls++
				if b.StartRow != next {
					t.Fatalf("应从 %d 开始，实际为 %d", next, b.StartRow)
				}
				if next == 25000 {
					if b.RowLimit != 1 {
						t.Fatalf("只应探测一行: %d", b.RowLimit)
					}
					if over {
						return detailFixtureRows(next, 1)
					}
					return `{}`
				}
				if b.RowLimit != 1000 || next > 25000 {
					t.Fatalf("超出每批或总请求上限: %+v", b)
				}
				next += b.RowLimit
				return detailFixtureRows(b.StartRow, b.RowLimit)
			})
			snap, err := CollectSearch(context.Background(), g, contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: key.WorkspaceID, SiteID: 34}, key, time.Now())
			if err != nil || snap.Partial != over || len(snap.Rows) != 25000 || calls != 26 || over && !strings.Contains(snap.Note, "25000") {
				t.Fatalf("完整/截断判断错误: rows=%d partial=%v calls=%d err=%v", len(snap.Rows), snap.Partial, calls, err)
			}
		})
	}
}

func TestInvalidSearchScopeOrFilterNeverCallsUpstream(t *testing.T) {
	for _, mutate := range []func(*SearchKey){
		func(k *SearchKey) { k.Dimension = "date" }, func(k *SearchKey) { k.Filter = "fixture" },
		func(k *SearchKey) { k.FilterDimension = "page" }, func(k *SearchKey) { k.FilterDimension, k.Filter = "query", "same" },
		func(k *SearchKey) { k.WorkspaceID++ }, func(k *SearchKey) { k.Site = "" }, func(k *SearchKey) { k.Account = "" },
		func(k *SearchKey) { k.Start = "" }, func(k *SearchKey) { k.End = "2026-02-30" },
	} {
		k := demoSearchKey()
		mutate(&k)
		g, tokens := fixtureDetailProvider(t, k, 100, func(detailBody) string { t.Fatal("无效查询发出了上游请求"); return "" })
		if _, err := CollectSearch(context.Background(), g, contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 19, SiteID: 34}, k, time.Now()); err == nil || tokens.calls != 0 {
			t.Fatalf("接受了无效查询: %+v", k)
		}
	}
}
