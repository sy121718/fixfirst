package crawl

import (
	"strings"
	"testing"
)

// jsonLDPage 把单条 JSON-LD 脚本包成可解析的最小页面。
func jsonLDPage(script string) *parsedPage {
	return parseHTML(`<html><head><script type="application/ld+json">`+script+`</script></head><body></body></html>`,
		"https://example.com/page")
}

// extractSingleJSONLD 取页面内唯一一条 JSON-LD 校验结果。
func extractSingleJSONLD(t *testing.T, script string) JSONLDBlock {
	t.Helper()
	blocks := ExtractJSONLD(jsonLDPage(script))
	if len(blocks) != 1 {
		t.Fatalf("期望 1 个 JSON-LD 块，得到 %d 个", len(blocks))
	}
	return blocks[0]
}

func TestJSONLDSingleObject(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":"https://schema.org","@type":"Article","headline":"标题",
"author":{"@type":"Person","name":"作者"},"datePublished":"2026-01-02","image":"https://example.com/a.jpg"}`)
	if !block.Valid || block.Type != "Article" || block.Error != "" {
		t.Fatalf("单对象 JSON-LD 应有效: %+v", block)
	}
	if block.Context != "https://schema.org" {
		t.Fatalf("@context 未提取: %q", block.Context)
	}
	if len(block.Types) != 1 || block.Types[0] != "Article" {
		t.Fatalf("Types 不符: %v", block.Types)
	}
	if len(block.Warnings) != 0 {
		t.Fatalf("字段完整时不应有 warning: %v", block.Warnings)
	}
}

func TestJSONLDTypeArray(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":"https://schema.org","@type":["Article","NewsArticle"],
"headline":"h","author":{"@type":"Person","name":"a"},"datePublished":"2026-01-02","image":"https://example.com/a.jpg"}`)
	if !block.Valid || block.Type != "Article" {
		t.Fatalf("@type 数组应有效: %+v", block)
	}
	if len(block.Types) != 2 || block.Types[1] != "NewsArticle" {
		t.Fatalf("@type 数组未展开: %v", block.Types)
	}
}

func TestJSONLDYoastGraph(t *testing.T) {
	script := `{"@context":"https://schema.org","@graph":[
{"@type":"WebPage","@id":"https://example.com/page","url":"https://example.com/page"},
{"@type":"Article","headline":"Yoast 文章","author":{"@type":"Person","name":"作者"},
 "datePublished":"2026-01-02","image":"https://example.com/a.jpg",
 "publisher":{"@type":"Organization","name":"Example","url":"https://example.com"}}]}`
	block := extractSingleJSONLD(t, script)
	if !block.Valid {
		t.Fatalf("Yoast @graph 应判有效: %+v", block)
	}
	if len(block.Types) != 2 || block.Types[0] != "WebPage" || block.Types[1] != "Article" {
		t.Fatalf("@graph 未递归展开: %v", block.Types)
	}
	// publisher 是属性内嵌套对象，不是顶层实体，不应进入 Types。
	for _, nodeType := range block.Types {
		if nodeType == "Organization" {
			t.Fatalf("属性内嵌套节点不应作为实体提取: %v", block.Types)
		}
	}
	if len(block.Warnings) != 0 {
		t.Fatalf("字段完整时不应有 warning: %v", block.Warnings)
	}
}

func TestJSONLDShopifyProductGraph(t *testing.T) {
	script := `{"@context":"http://schema.org","@type":"Product","name":"雪纺衫",
"image":"https://cdn.example.com/p.jpg",
"offers":{"@type":"Offer","price":"19.90","priceCurrency":"CNY","availability":"https://schema.org/InStock"}}`
	block := extractSingleJSONLD(t, script)
	if !block.Valid || block.Type != "Product" {
		t.Fatalf("Shopify 商品 JSON-LD 应有效: %+v", block)
	}
	if block.Context != "http://schema.org" {
		t.Fatalf("@context 不符: %q", block.Context)
	}
	if len(block.Warnings) != 0 {
		t.Fatalf("offers 完整时不应有 warning: %v", block.Warnings)
	}
}

func TestJSONLDShopifyGraph(t *testing.T) {
	script := `{"@context":"https://schema.org","@graph":[
{"@type":"Product","name":"雪纺衫",
 "offers":{"@type":"Offer","price":"19.90","availability":"https://schema.org/InStock"}},
{"@type":"BreadcrumbList","itemListElement":[
 {"@type":"ListItem","position":1,"name":"首页","item":"https://example.com"}]}]}`
	block := extractSingleJSONLD(t, script)
	if !block.Valid {
		t.Fatalf("Shopify @graph 应判有效: %+v", block)
	}
	if len(block.Types) != 2 || block.Types[0] != "Product" || block.Types[1] != "BreadcrumbList" {
		t.Fatalf("@graph 展开结果不符: %v", block.Types)
	}
	if len(block.Warnings) != 0 {
		t.Fatalf("字段完整时不应有 warning: %v", block.Warnings)
	}
}

func TestJSONLDTopLevelArray(t *testing.T) {
	script := `[{"@context":"https://schema.org","@type":"Organization","name":"Example","url":"https://example.com"},
{"@type":"WebSite","name":"Example"}]`
	block := extractSingleJSONLD(t, script)
	if !block.Valid {
		t.Fatalf("顶层数组 JSON-LD 应有效: %+v", block)
	}
	if len(block.Types) != 2 || block.Types[0] != "Organization" || block.Types[1] != "WebSite" {
		t.Fatalf("顶层数组未展开: %v", block.Types)
	}
}

func TestJSONLDContextAsVocabObject(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":{"@vocab":"https://schema.org"},"@type":"Organization",
"name":"Example","url":"https://example.com"}`)
	if !block.Valid || block.Context != "https://schema.org" {
		t.Fatalf("@vocab 形式的 @context 应可用: %+v", block)
	}
}

func TestJSONLDMissingContext(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@type":"Article","headline":"h"}`)
	if block.Valid {
		t.Fatalf("缺 @context 应判无效: %+v", block)
	}
	if block.Error != JSONLDErrorMissingContext {
		t.Fatalf("错误分类应为 missing_context，实得 %q", block.Error)
	}
}

func TestJSONLDMissingType(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":"https://schema.org","name":"x"}`)
	if block.Valid || block.Type != "" {
		t.Fatalf("缺 @type 应判无效: %+v", block)
	}
	if block.Error != JSONLDErrorMissingType {
		t.Fatalf("错误分类应为 missing_type，实得 %q", block.Error)
	}
}

func TestJSONLDEmptyGraph(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":"https://schema.org","@graph":[]}`)
	if block.Valid {
		t.Fatalf("空 @graph 应判无效: %+v", block)
	}
	if block.Error != JSONLDErrorMissingType {
		t.Fatalf("空 @graph 应归类 missing_type，实得 %q", block.Error)
	}
}

func TestJSONLDInvalidJSON(t *testing.T) {
	block := extractSingleJSONLD(t, `{"@context":`)
	if block.Valid {
		t.Fatalf("语法错误应判无效: %+v", block)
	}
	if block.Error != JSONLDErrorInvalidJSON {
		t.Fatalf("错误分类应为 invalid_json，实得 %q", block.Error)
	}

	// 空白脚本同样算语法错误，而不是静默通过。
	empty := extractSingleJSONLD(t, "   ")
	if empty.Valid || empty.Error != JSONLDErrorInvalidJSON {
		t.Fatalf("空脚本应归类 invalid_json: %+v", empty)
	}
}

func TestJSONLDRichResultWarnings(t *testing.T) {
	script := `{"@context":"https://schema.org","@graph":[
{"@type":"Article","headline":"只有标题"},
{"@type":"BreadcrumbList"},
{"@type":"FAQPage","mainEntity":[]},
{"@type":"Product","name":"x","offers":{"@type":"Offer"}}]}`
	block := extractSingleJSONLD(t, script)
	if !block.Valid {
		t.Fatalf("Rich Results 字段缺失不应判为语法失败: %+v", block)
	}
	want := []string{
		"Article 缺少必填属性 author",
		"Article 缺少必填属性 datePublished",
		"Article 缺少必填属性 image",
		"BreadcrumbList 缺少必填属性 itemListElement",
		"FAQPage 缺少必填属性 mainEntity",
		"Product.offers 缺少 price 或 priceSpecification",
		"Product.offers 缺少 availability",
	}
	joined := strings.Join(block.Warnings, "\n")
	for _, item := range want {
		if !strings.Contains(joined, item) {
			t.Fatalf("缺少 warning %q，实得 %v", item, block.Warnings)
		}
	}
}

func TestJSONLDPlainScriptIgnored(t *testing.T) {
	js := `<html><head><script>var a = 1;</script></head><body></body></html>`
	if len(ExtractJSONLD(parseHTML(js, "https://example.com/"))) != 0 {
		t.Fatal("普通 script 不应作为 JSON-LD")
	}
	if len(ExtractJSONLD(nil)) != 0 {
		t.Fatal("nil 页面不应产出 JSON-LD 块")
	}
}
