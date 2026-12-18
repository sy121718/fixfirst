package articlelib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ProductImage 是来源可核验的站点媒体。
type ProductImage struct {
	URL, Alt      string
	Width, Height int
}

// Product 是去掉价格等商业字段的站点商品快照。
type Product struct {
	ID, SKU, Name, Link, Status, StockStatus, Brand, Source string
	Categories                                              []string
	Attributes                                              []string
	Image                                                   ProductImage
	FetchedAt                                               time.Time
}

// ContentHash 只绑定会改变事实或渲染内容的字段。
func (p Product) ContentHash() string {
	p.FetchedAt = time.Time{}
	raw, _ := json.Marshal(p)
	return digest(string(raw))
}

// ProductSource 是固定于一个站点的只读商品目录。
type ProductSource interface {
	Search(context.Context, string, int) ([]Product, error)
	Get(context.Context, string) (Product, error)
}

// WooProducts 使用站点配置的 WooCommerce REST 只读凭据。
type WooProducts struct {
	SiteURL     string
	Key, Secret string
	HTTP        *http.Client
}

type wooProduct struct {
	ID                           int64
	SKU, Name, Permalink, Status string
	StockStatus                  string `json:"stock_status"`
	Categories                   []struct{ Name string }
	Brands                       []struct{ Name string }
	Attributes                   []struct {
		Name    string
		Options []string
		Visible bool
	}
	Images []struct {
		Src, Alt      string
		Width, Height int
	}
}

// Search 查询已上架商品。
func (w WooProducts) Search(ctx context.Context, query string, limit int) ([]Product, error) {
	limit = min(max(limit, 1), 30)
	return w.read(ctx, url.Values{"status": {"publish"}, "search": {query}, "per_page": {strconv.Itoa(limit)}})
}

// Get 按唯一 SKU 读取已上架商品。
func (w WooProducts) Get(ctx context.Context, sku string) (Product, error) {
	if strings.TrimSpace(sku) == "" {
		return Product{}, errors.New("商品 SKU 不能为空")
	}
	products, err := w.read(ctx, url.Values{"status": {"publish"}, "sku": {sku}, "per_page": {"2"}})
	if err != nil {
		return Product{}, err
	}
	if len(products) != 1 || products[0].SKU != sku {
		return Product{}, fmt.Errorf("当前站点找不到唯一商品 SKU %q", sku)
	}
	return products[0], nil
}

func (w WooProducts) read(ctx context.Context, query url.Values) ([]Product, error) {
	site, err := siteURL(w.SiteURL)
	if err != nil {
		return nil, err
	}
	endpoint := site.JoinPath("wp-json", "wc", "v3", "products")
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("商品接口地址无效")
	}
	if w.Key != "" && w.Secret != "" {
		req.SetBasicAuth(w.Key, w.Secret)
	}
	var raw []wooProduct
	if err := productJSON(w.HTTP, req, &raw); err != nil {
		return nil, err
	}
	out := make([]Product, 0, len(raw))
	for _, item := range raw {
		if item.ID <= 0 || item.Status != "publish" || item.Name == "" || !sameProductSite(site, item.Permalink) {
			continue
		}
		p := Product{ID: strconv.FormatInt(item.ID, 10), SKU: item.SKU, Name: item.Name, Link: item.Permalink, Status: item.Status, StockStatus: item.StockStatus, Source: "woocommerce", FetchedAt: time.Now().UTC()}
		for _, category := range item.Categories {
			p.Categories = append(p.Categories, category.Name)
		}
		if len(item.Brands) > 0 {
			p.Brand = item.Brands[0].Name
		}
		for _, a := range item.Attributes {
			if a.Visible && len(a.Options) > 0 {
				p.Attributes = append(p.Attributes, a.Name+" "+strings.Join(a.Options, "、"))
			}
		}
		if len(item.Images) > 0 {
			image := item.Images[0]
			if sameProductSite(site, image.Src) {
				p.Image = ProductImage{URL: image.Src, Alt: image.Alt, Width: image.Width, Height: image.Height}
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func productJSON(client *http.Client, req *http.Request, out any) error {
	resp, err := productRequest(client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 || json.Unmarshal(raw, out) != nil {
		return errors.New("商品来源响应不可读")
	}
	return nil
}

func productRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	copy := http.Client{Timeout: 15 * time.Second}
	if client != nil {
		copy = *client
	}
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := copy.Do(req)
	if err != nil {
		return nil, errors.New("商品来源请求失败")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("商品来源返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func siteURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("商品站点须使用有效 HTTPS 地址")
	}
	return u, nil
}

func sameProductSite(site *url.URL, raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(site.Host, u.Host)
}

// RenderedProducts 保存目标站展开后正文和实际使用的商品原始快照。
type RenderedProducts struct {
	HTML, SHA256 string
	Products     []Product
	Warnings     []string
}

var productPlaceholder = regexp.MustCompile(`\{\{product-card:([^:{}\s]+):(dual|horizontal)\}\}`)
var productCard = template.Must(template.New("card").Parse(`<div class="seo-product-card seo-product-card-{{.Layout}}" style="background:#f8fafc;border:1px solid #cbd5e1;border-radius:12px;padding:16px;margin:16px 0;color:#0f172a;font-family:inherit;line-height:1.55">{{if .Image}}<div style="background:#ffffff;border:1px solid #e2e8f0;border-radius:8px;padding:8px;margin-bottom:12px;text-align:center"><img src="{{.Product.Image.URL}}" alt="{{.Product.Image.Alt}}" width="{{.Product.Image.Width}}" height="{{.Product.Image.Height}}" loading="lazy" style="max-width:100%;height:auto"></div>{{end}}<p style="margin:0 0 8px;font-size:1.05rem;font-weight:600;color:#0f172a"><a href="{{.Product.Link}}" style="color:#005fcc;text-decoration:underline">{{.Product.Name}}</a></p>{{if .Product.Attributes}}<ul style="margin:0;padding-left:1.2rem;color:#334155;font-size:0.92rem">{{range .Product.Attributes}}<li>{{.}}</li>{{end}}</ul>{{end}}</div>`))

// RenderProducts 展开源码占位符，拒绝无法核验的商品，并按目标市场控制商品图。
func RenderProducts(ctx context.Context, html, site string, source ProductSource, allowImages bool) (RenderedProducts, error) {
	var out RenderedProducts
	matches := productPlaceholder.FindAllStringSubmatchIndex(html, -1)
	siteURL, err := siteURL(site)
	if len(matches) > 0 && (err != nil || source == nil) {
		return out, errors.New("需要配置当前站点的商品来源")
	}
	var rendered bytes.Buffer
	at := 0
	cache := map[string]Product{}
	for _, pos := range matches {
		rendered.WriteString(html[at:pos[0]])
		sku, layout := html[pos[2]:pos[3]], html[pos[4]:pos[5]]
		p, ok := cache[sku]
		if !ok {
			p, err = source.Get(ctx, sku)
			if err != nil {
				return RenderedProducts{}, err
			}
			if p.ID == "" || p.SKU != sku || p.Name == "" || p.Status != "publish" || !sameProductSite(siteURL, p.Link) {
				return RenderedProducts{}, fmt.Errorf("商品 %q 未核验或不属于当前站点", sku)
			}
			cache[sku] = p
			out.Products = append(out.Products, p)
		}
		image := allowImages && p.Image.Alt != "" && p.Image.Width > 0 && p.Image.Height > 0 && sameProductSite(siteURL, p.Image.URL)
		if allowImages && !image {
			out.Warnings = append(out.Warnings, "商品 "+sku+" 缺少经核验的主图、尺寸或替代文本")
		}
		if err := productCard.Execute(&rendered, struct {
			Product Product
			Layout  string
			Image   bool
		}{p, layout, image}); err != nil {
			return RenderedProducts{}, err
		}
		at = pos[1]
	}
	rendered.WriteString(html[at:])
	out.HTML = rendered.String()
	if strings.Contains(out.HTML, "{{product-card:") {
		return RenderedProducts{}, errors.New("商品占位符格式无效")
	}
	out.SHA256 = digest(out.HTML)
	return out, nil
}

// VerifyProducts 重读已审批商品，商品变动时要求重新渲染和审批。
func VerifyProducts(ctx context.Context, source ProductSource, previous []Product) error {
	for _, p := range previous {
		current, err := source.Get(ctx, p.SKU)
		if err != nil {
			return err
		}
		if current.Status != "publish" || current.ContentHash() != p.ContentHash() {
			return fmt.Errorf("商品 %q 已变化，请重新渲染并送审", p.SKU)
		}
	}
	return nil
}
