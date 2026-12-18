package articlelib

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const previewHeader = `<!doctype html><html lang="zh"><head><meta charset="UTF-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https: data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none';"><meta name="referrer" content="no-referrer"><title>文章预览</title><style>body{max-width:50rem;margin:2rem auto;padding:0 1rem;background:#ffffff;color:#0f172a;font:1rem/1.65 system-ui,-apple-system,sans-serif}h2{font-size:1.75rem;line-height:1.3;margin:1.8rem 0 .8rem;color:#0f172a}h3{font-size:1.375rem;line-height:1.35;margin:1.4rem 0 .6rem;color:#0f172a}a{color:#005fcc}img{max-width:100%;height:auto}table{display:block;overflow:auto;border-collapse:collapse;margin:1.25rem 0}thead th{background:#f1f5f9;color:#0f172a;font-weight:600}td,th{padding:.6rem .75rem;border:1px solid #cbd5e1;text-align:left}tbody tr:nth-child(even){background:#f8fafc}.seo-summary-card,.seo-product-card{background:#f8fafc;border:1px solid #cbd5e1;border-radius:12px;padding:1rem 1.25rem;margin:1.25rem 0}.seo-split-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(16rem,1fr));gap:1rem;margin:1.25rem 0}.seo-callout{background:#fffbeb;border-left:4px solid #b45309;border-radius:8px;padding:.9rem 1.1rem;margin:1.25rem 0;color:#0f172a}details{background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;padding:.75rem 1rem;margin:.75rem 0}summary{font-weight:600;color:#0f172a;cursor:pointer}figcaption{color:#334155;font-size:.875rem;margin-top:.4rem}</style></head><body>`

// PreviewFile 在私有缓存目录生成禁用脚本、基础 URL 与表单的预览文件。
func PreviewFile(cacheDir, body string) (string, error) {
	dir := filepath.Join(cacheDir, "article-previews")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return "", errors.New("文章预览目录须为专用 0700 目录")
	}
	f, err := os.CreateTemp(dir, "article-*.html")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_, writeErr := io.WriteString(f, previewHeader+body+"</body></html>")
	if err := errors.Join(writeErr, f.Close()); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
