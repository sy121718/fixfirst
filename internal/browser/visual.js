function inspectVisualPage(selector, role, checkInteractive) {
    // 借鉴 go_wp pkg/test/browser/visual.js：
    // 1. M3 五种语义角色字号/行高建议（Advice，不作硬门禁）；
    // 2. 沿祖先链 alpha 合成纯色背景 -> WCAG 2.1 真实对比度（4.5 / 大字 3.0），复杂背景归入 Review；
    // 3. 整页横向溢出、元素内容裁剪、交互目标中心被遮挡、破损图片；
    // 4. Performance API 只读读取 buffered layout-shift（CLS + 偏移节点）与失败/慢速资源。
    const minimum = {body: 12, label: 11, title: 14, headline: 24, display: 36};
    const result = {
        errors: [],
        advice: [],
        review: [],
        measured: 0,
        viewportWidth: window.innerWidth || 0,
        scrollWidth: document.documentElement ? document.documentElement.scrollWidth : 0,
        cls: 0,
        layoutShifts: [],
        brokenImages: [],
        resourceAnomalies: []
    };

    if (result.scrollWidth > result.viewportWidth + 1) {
        result.errors.push(`整页横向溢出 ${result.scrollWidth} > ${result.viewportWidth}`);
    }

    function rgba(css) {
        if (!css || !/^rgba?\(/.test(css)) return null;
        const v = css.match(/[\d.]+/g);
        if (!v || v.length < 3) return null;
        return [Number(v[0]), Number(v[1]), Number(v[2]), v[3] !== undefined ? Number(v[3]) : 1];
    }
    function over(top, base) {
        return [
            top[0] * top[3] + base[0] * (1 - top[3]),
            top[1] * top[3] + base[1] * (1 - top[3]),
            top[2] * top[3] + base[2] * (1 - top[3])
        ];
    }
    function luminance(rgb) {
        const [r, g, b] = rgb.map(n => n / 255).map(v =>
            v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4));
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    }
    function nodeLabel(n) {
        if (!n) return 'null';
        let c = n.className;
        if (c && typeof c !== 'string') c = (c.baseVal || '');
        c = String(c || '').trim().replace(/\s+/g, '.');
        return (n.tagName || n.nodeName || '').toLowerCase() + (n.id ? '#' + n.id : '') + (c ? '.' + c : '');
    }
    function background(el) {
        const layers = [];
        let opaque = false;
        for (let p = el; p; p = p.parentElement) {
            const s = getComputedStyle(p);
            if (s.opacity !== '1' || s.mixBlendMode !== 'normal' || s.filter !== 'none') return null;
            if (opaque) continue;
            const color = rgba(s.backgroundColor);
            if (!color || s.backgroundImage !== 'none') return null;
            layers.push(color);
            opaque = color[3] === 1;
        }
        const scheme = document.documentElement ? getComputedStyle(document.documentElement).colorScheme : 'normal';
        if (!opaque && scheme && scheme !== 'normal' && scheme !== 'light') return null;
        return layers.reduceRight((base, top) => over(top, base), [255, 255, 255]);
    }
    function inferRole(el) {
        if (role && Object.prototype.hasOwnProperty.call(minimum, role)) return role;
        const tag = el.localName;
        if (tag === 'h1') return 'display';
        if (tag === 'h2') return 'headline';
        if (tag === 'h3' || tag === 'h4' || tag === 'th') return 'title';
        if (tag === 'a' || tag === 'button' || tag === 'label' || tag === 'summary') return 'label';
        return 'body';
    }
    function isVisible(el) {
        if (!(el instanceof HTMLElement)) return false;
        if (typeof el.checkVisibility === 'function') {
            if (!el.checkVisibility({opacityProperty: true, visibilityProperty: true})) return false;
        }
        const rect = el.getBoundingClientRect();
        return rect.width > 1 && rect.height > 1;
    }

    const query = selector && selector.trim() ? selector.trim() : 'h1,h2,h3,h4,p,li,a,button,th,td,figcaption,summary';
    const rawTargets = Array.from(document.querySelectorAll(query));
    const targets = rawTargets.filter(el =>
        isVisible(el) &&
        !el.closest('[aria-hidden="true"], [inert], :disabled') &&
        el.innerText && el.innerText.trim() &&
        !Array.from(el.children).some(c => c instanceof HTMLElement && c.innerText && c.innerText.trim())
    ).slice(0, 200);

    if (selector && selector.trim() && !targets.length) {
        result.errors.push(`选择器 ${selector} 未命中可见文字元素`);
    }

    targets.forEach((el, index) => {
        const id = `${nodeLabel(el)}[${index}]`;
        const style = getComputedStyle(el);
        const r = inferRole(el);

        if ((['hidden', 'clip'].includes(style.overflowX) && el.scrollWidth > el.clientWidth + 1) ||
            (['hidden', 'clip'].includes(style.overflowY) && el.scrollHeight > el.clientHeight + 1)) {
            result.errors.push(`${id} 内容被裁剪`);
        }

        if (checkInteractive && el.matches('a[href], button, [role="button"]')) {
            const box = el.getBoundingClientRect();
            const cx = box.x + box.width / 2;
            const cy = box.y + box.height / 2;
            if (cx >= 0 && cy >= 0 && cx <= window.innerWidth && cy <= window.innerHeight) {
                const hit = document.elementFromPoint(cx, cy);
                if (hit && !el.contains(hit) && !hit.contains(el)) {
                    result.errors.push(`${id} 中心被遮挡，命中 ${nodeLabel(hit)}`);
                }
            }
        }

        const size = parseFloat(style.fontSize);
        const line = parseFloat(style.lineHeight);
        const ratio = (r === 'label' || r === 'body') ? 1.35 : 1.1;
        if (!Number.isNaN(size) && (size < minimum[r] || (!Number.isNaN(line) && line < size * ratio))) {
            if (result.advice.length < 40) {
                result.advice.push(`${id} ${r} ${style.fontSize}/${style.lineHeight}，建议字号 >= ${minimum[r]}px，行高 >= ${ratio}x`);
            }
        }

        const fg = rgba(style.webkitTextFillColor || style.color);
        const bg = background(el);
        if (!fg || !bg || (style.textShadow && style.textShadow !== 'none')) {
            if (result.review.length < 40) {
                result.review.push(`${id} 复杂背景或文字阴影需人工/视觉模型复核`);
            }
            return;
        }
        const a = luminance(over(fg, bg));
        const b = luminance(bg);
        const contrast = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
        const required = (size >= 24 || (size >= 14 * 96 / 72 && Number(style.fontWeight) >= 700)) ? 3.0 : 4.5;
        result.measured++;
        if (contrast < required) {
            result.errors.push(`${id} ${style.color} / rgb(${bg.map(Math.round).join(',')}) 对比度 ${contrast.toFixed(2)} < ${required}`);
        }
    });

    // 检查破损图片与缺失显式尺寸的图片
    Array.from(document.querySelectorAll('img')).slice(0, 100).forEach((img, idx) => {
        if (!img.complete) return;
        if (img.naturalWidth === 0) {
            result.brokenImages.push(img.currentSrc || img.src || `img[${idx}]`);
        } else if (!img.getAttribute('width') || !img.getAttribute('height')) {
            if (result.advice.length < 40) {
                result.advice.push(`img[${idx}] 缺少显式 width/height 属性，存在 CLS 风险`);
            }
        }
    });
    if (result.brokenImages.length > 0) {
        result.errors.push(`存在 ${result.brokenImages.length} 张加载失败图片`);
    }

    // 只读读取已缓冲的 Layout Shift（CLS 溯源）
    try {
        const shifts = performance.getEntriesByType('layout-shift') || [];
        let totalCLS = 0;
        for (const e of shifts) {
            if (e.hadRecentInput) continue;
            totalCLS += e.value || 0;
            if (result.layoutShifts.length < 20 && (e.value || 0) >= 0.001) {
                const srcs = (e.sources || []).map(s => nodeLabel(s.node)).filter(Boolean);
                result.layoutShifts.push({
                    value: Math.round((e.value || 0) * 10000) / 10000,
                    startTimeMs: Math.round(e.startTime || 0),
                    sources: srcs
                });
            }
        }
        result.cls = Math.round(totalCLS * 10000) / 10000;
        if (result.cls > 0.1) {
            result.errors.push(`累计布局偏移 CLS ${result.cls} > 0.1`);
        }
    } catch (_) {}

    // 只读读取资源加载异常（HTTP >= 400 或超慢 > 3000ms）
    try {
        const resources = performance.getEntriesByType('resource') || [];
        for (const r of resources) {
            const status = typeof r.responseStatus === 'number' ? r.responseStatus : 0;
            const dur = Math.round(r.duration || 0);
            if (status >= 400) {
                if (result.resourceAnomalies.length < 30) {
                    result.resourceAnomalies.push({
                        url: r.name || '',
                        initiatorType: r.initiatorType || '',
                        status: status,
                        durationMs: dur,
                        reason: `HTTP ${status}`
                    });
                }
            } else if (dur > 3000) {
                if (result.resourceAnomalies.length < 30) {
                    result.resourceAnomalies.push({
                        url: r.name || '',
                        initiatorType: r.initiatorType || '',
                        status: status,
                        durationMs: dur,
                        reason: `慢资源 ${dur}ms`
                    });
                }
            }
        }
    } catch (_) {}

    return result;
}
