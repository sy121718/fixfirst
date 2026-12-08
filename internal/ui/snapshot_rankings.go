package ui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/rank"
)

// rankingsSnapshot 是排名页的只读快照。
//
// 取数（ListKeywords + RecentPairs）与统计（tracked/top10/improved/missing）
// 全部在后台 goroutine 里一次算完：render 只读内存，面板每帧零查询、零排序。
// 统计之所以要预计算，是因为它本身就是"全量遍历 + 查表"，留在 render 里会
// 随关键词数量线性增长，而那正是每帧都要付的代价。
type rankingsSnapshot struct {
	// keywords 是该站已跟踪的关键词；顺序由数据源决定，render 不再排序。
	keywords []rank.Keyword
	// pairs 是关键词 ID → [最新, 上次] 两次检查。
	pairs map[string][2]rank.Check

	// siteKey 是本次取数实际使用的站点键，便于从快照判断作用域。
	siteKey string

	// 以下四项是渲染期统计的预计算结果。
	tracked  int
	top10    int
	improved int
	missing  int
}

// rankingsSnapshotKey 把作用域编码成快照 key：排名只按站点隔离。
func rankingsSnapshotKey(siteKey string) string { return "rank|" + siteKey }

// loadRankings 在后台取数并预计算统计：不碰 *ui.Context，也不修改任何 Shell 字段。
func (s *Shell) loadRankings(_ context.Context, siteKey string) (rankingsSnapshot, error) {
	snap := rankingsSnapshot{siteKey: siteKey}
	if s.dep.Rankings == nil {
		return snap, nil
	}
	snap.keywords = s.dep.Rankings.ListKeywords(siteKey)
	snap.pairs = rankPairs(s.dep.Rankings, siteKey, snap.keywords)
	snap.tracked, snap.top10, snap.improved, snap.missing = rankKeywordStats(snap.keywords, snap.pairs)
	return snap, nil
}

// refreshRankings 每帧调用，零 I/O：只在首帧、切站或显式失效之后启动一次后台加载。
//
// 重复调用是幂等的：同 key 且已加载成功时 snapshotRefresh 直接返回；已有加载
// 在飞时不重复启动。写操作（新增/删除关键词、付费检查完成）调用
// s.rankingsSnap.invalidate() 即可让下一帧自动重载。
func (s *Shell) refreshRankings(c *ui.Context) {
	if s.dep.Rankings == nil || s.currentSite == nil {
		return
	}
	siteKey := s.currentSite.Key
	snapshotRefresh(s, c, &s.rankingsSnap, rankingsSnapshotKey(siteKey), func(ctx context.Context) (rankingsSnapshot, error) {
		return s.loadRankings(ctx, siteKey)
	})
}

// rankKeywordStats 统计跟踪数、前 10 名、有提升、未上榜。
//
// 口径与改造前 render 内的循环逐行等价：没有最新检查或最新未上榜计入 missing；
// 位置在 1..10 计入 top10；没有上次检查、上次未上榜，或位置变前计入 improved。
func rankKeywordStats(keywords []rank.Keyword, pairs map[string][2]rank.Check) (tracked, top10, improved, missing int) {
	for _, kw := range keywords {
		tracked++
		latest, hasLatest := pairs[kw.ID][0], !pairs[kw.ID][0].At.IsZero()
		if !hasLatest || !latest.Found {
			missing++
			continue
		}
		if latest.Position <= 10 && latest.Position > 0 {
			top10++
		}
		previous, hasPrevious := pairs[kw.ID][1], !pairs[kw.ID][1].At.IsZero()
		if !hasPrevious || !previous.Found || latest.Position < previous.Position {
			improved++
		}
	}
	return tracked, top10, improved, missing
}
