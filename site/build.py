#!/usr/bin/env python3
"""Builds the project website (GitHub Pages) into _site/.

Standard library only. Pages and posts are HTML fragments; this script adds
the shared header and footer, the blog index, the Atom feed and the
sitemap. A post is either site/posts/<lang>/<slug>.md (Markdown with its
title and date at the top, see site/README.md) or site/posts/<lang>/<slug>.html
listed in site/posts.json. Screenshots come from docs/images (assets/img on
the site).

    python3 site/build.py            # writes _site/
    python3 site/build.py --drafts   # also drafts and posts dated in the future
    python3 -m http.server -d _site  # look at it on http://localhost:8000/
"""
import datetime
import glob
import html
import json
import os
import re
import shutil
import sys

import mdlite

SITE = "https://githubflyideas.github.io/vyos-sflow/"
HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
OUT = os.path.join(REPO, "_site")
FONTS = ("https://fonts.googleapis.com/css2?family=Source+Serif+4:opsz,wght@8..60,600;8..60,800"
         "&family=IBM+Plex+Sans:wght@400;500;600;700&family=JetBrains+Mono:wght@400;600&display=swap")
MARK = ('<svg viewBox="0 0 56 56" aria-hidden="true"><rect width="56" height="56" rx="12" fill="#2a78d6"/>'
        '<path d="M10 40l12-16 10 8 14-20" stroke="#fff" stroke-width="5" stroke-linecap="round" '
        'stroke-linejoin="round" fill="none"/><circle cx="46" cy="12" r="4" fill="#fff"/></svg>')
NAV = [("home", "", "Home"), ("demo", "demo/", "Demo"), ("blog", "blog/", "Blog"),
       ("", "https://github.com/githubflyideas/vyos-sflow/releases", "Download"),
       ("", "https://github.com/githubflyideas/vyos-sflow", "GitHub")]
# html lang and text direction of each post language
LANGS = {"ar": "rtl", "ur": "rtl"}
# directory name -> (BCP 47 tag for lang/hreflang, og:locale, index label)
LANG_META = {
    "en": ("en", "en_US", "EN"), "zh": ("zh-CN", "zh_CN", "简体中文"),
    "zh-tw": ("zh-TW", "zh_TW", "繁體中文"), "hi": ("hi", "hi_IN", "HI"),
    "es": ("es", "es_ES", "ES"), "ar": ("ar", "ar_EG", "AR"),
    "fr": ("fr", "fr_FR", "FR"), "bn": ("bn", "bn_BD", "BN"),
    "pt": ("pt", "pt_BR", "PT"), "ru": ("ru", "ru_RU", "RU"),
    "id": ("id", "id_ID", "ID"), "ur": ("ur", "ur_PK", "UR"),
    "de": ("de", "de_DE", "DE"), "ja": ("ja", "ja_JP", "JA"),
    "vi": ("vi", "vi_VN", "VI"), "ko": ("ko", "ko_KR", "한국어"),
}
def lang_tag(lang): return LANG_META.get(lang, (lang, lang, lang.upper()))[0]
def og_locale(lang): return LANG_META.get(lang, (lang, lang, ""))[1]
def lang_label(lang): return LANG_META.get(lang, (lang, lang, lang.upper()))[2]
# language switcher: population order, Traditional Chinese after Korean
LANG_ORDER = ["en", "zh", "hi", "es", "ar", "fr", "bn", "pt", "ru", "id",
              "ur", "de", "ja", "vi", "ko", "zh-tw"]
SWITCH_LABEL = {"en": "English", "zh": "简体中文", "hi": "हिन्दी", "es": "Español",
                "ar": "العربية", "fr": "Français", "bn": "বাংলা", "pt": "Português",
                "ru": "Русский", "id": "Bahasa Indonesia", "ur": "اردو", "de": "Deutsch",
                "ja": "日本語", "vi": "Tiếng Việt", "ko": "한국어", "zh-tw": "繁體中文"}
# fonts for scripts the Latin faces do not cover: (Google Fonts families, display stack, body stack)
SCRIPT_FONTS = {
    "zh": ("Noto+Serif+SC:wght@600;900&family=Noto+Sans+SC:wght@400;500;700",
           '"Noto Serif SC","Songti SC",serif', '"Noto Sans SC","PingFang SC","Microsoft YaHei",sans-serif'),
    "zh-tw": ("Noto+Serif+TC:wght@600;900&family=Noto+Sans+TC:wght@400;500;700",
           '"Noto Serif TC","Songti TC",serif', '"Noto Sans TC","PingFang TC","Microsoft JhengHei",sans-serif'),
    "ja": ("Noto+Serif+JP:wght@600;900&family=Noto+Sans+JP:wght@400;500;700",
           '"Noto Serif JP","Hiragino Mincho ProN",serif', '"Noto Sans JP","Hiragino Sans","Yu Gothic",sans-serif'),
    "ko": ("Noto+Serif+KR:wght@600;900&family=Noto+Sans+KR:wght@400;500;700",
           '"Noto Serif KR",serif', '"Noto Sans KR","Apple SD Gothic Neo","Malgun Gothic",sans-serif'),
    "ar": ("Noto+Naskh+Arabic:wght@600;700&family=IBM+Plex+Sans+Arabic:wght@400;500;600;700",
           '"Noto Naskh Arabic",serif', '"IBM Plex Sans Arabic",Tahoma,sans-serif'),
    "ur": ("Noto+Nastaliq+Urdu:wght@400;700",
           '"Noto Nastaliq Urdu","Jameel Noori Nastaleeq",serif', '"Noto Nastaliq Urdu","Jameel Noori Nastaleeq",serif'),
    "hi": ("Noto+Serif+Devanagari:wght@600;800&family=Noto+Sans+Devanagari:wght@400;500;700",
           '"Noto Serif Devanagari",serif', '"Noto Sans Devanagari","Mangal",sans-serif'),
    "bn": ("Noto+Serif+Bengali:wght@600;800&family=Noto+Sans+Bengali:wght@400;500;700",
           '"Noto Serif Bengali",serif', '"Noto Sans Bengali","Vrinda",sans-serif'),
}


def read(*p):
    with open(os.path.join(HERE, *p), encoding="utf-8") as f:
        return f.read()


def write(rel, text):
    path = os.path.join(OUT, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def page(rel, title, desc, body, cur="", image="assets/img/screenshots/vyos/web-overview.png", kind="website", lang="en", root=None, alternates=(), jsonld=None):
    """A whole page at rel (e.g. "blog/index.html") around a body fragment.
    {root} in the fragment becomes the relative way back to the site root."""
    if root is None:
        root = "../" * rel.count("/")
    canon = SITE + rel.removesuffix("index.html")
    current = ' aria-current="page"'
    nav = "".join(
        f'<a href="{h if h.startswith("http") else root + h}"{current if k and k == cur else ""}>{t}</a>'
        for k, h, t in NAV)
    d = LANGS.get(lang, "ltr")
    e = html.escape
    extra = ""
    if lang in SCRIPT_FONTS:
        fam, disp, bod = SCRIPT_FONTS[lang]
        extra = (f'<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family={fam}&display=swap">\n'
                 f'<style>:root{{--display:{disp};--body:{bod}}}</style>\n')
    alt = "".join(f'<link rel="alternate" hreflang="{h}" href="{u}">\n' for h, u in alternates)
    ld = ""
    if jsonld:
        ld = ('<script type="application/ld+json">'
              + json.dumps(jsonld, ensure_ascii=False).replace("</", "<\\/")
              + "</script>\n")
    return f"""<!doctype html>
<html lang="{lang_tag(lang)}" dir="{d}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{e(title)}</title>
<meta name="description" content="{e(desc)}">
<link rel="canonical" href="{canon}">\n{alt}<meta property="og:locale" content="{og_locale(lang)}">
<meta property="og:type" content="{kind}">
<meta property="og:title" content="{e(title)}">
<meta property="og:description" content="{e(desc)}">
<meta property="og:url" content="{canon}">
<meta property="og:image" content="{SITE}{image}">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="{e(title)}">
<meta name="twitter:description" content="{e(desc)}">
<meta name="twitter:image" content="{SITE}{image}">
{ld}
<link rel="icon" href="{root}assets/logo-mark.svg" type="image/svg+xml">
<link rel="alternate" type="application/atom+xml" title="vyos-sflow blog" href="{root}blog/feed.xml">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="{FONTS}">
<link rel="stylesheet" href="{root}assets/site.css">
{extra}</head>
<body>
<header class="site-head"><div class="in"><a class="brand" href="{root or './'}">{MARK}<span>vyos-<b>sflow</b></span></a><nav aria-label="Site">{nav}</nav></div></header>
{body.replace("{root}", root)}
<footer class="site-foot"><span>vyos-sflow · local sFlow traffic analysis for VyOS and Linux</span><span><a href="https://github.com/githubflyideas/vyos-sflow/blob/main/LICENSE">Licence</a> · <a href="https://github.com/githubflyideas/vyos-sflow/issues">Issues</a> · <a href="{root}blog/feed.xml">Feed</a></span></footer>
</body>
</html>
"""


def md_posts():
    """Posts written as site/posts/<lang>/<slug>.md, with their front matter."""
    out = []
    for path in sorted(glob.glob(os.path.join(HERE, "posts", "*", "*.md"))):
        lang = os.path.basename(os.path.dirname(path))
        rel = os.path.relpath(path, REPO)
        with open(path, encoding="utf-8") as f:
            meta, body = mdlite.front_matter(f.read())
        lines = body.replace("\r\n", "\n").split("\n")
        title = meta.get("title")
        if not title:
            # no title: line, so the first "# heading" is the title
            for k, line in enumerate(lines):
                if line.strip():
                    if line.startswith("# "):
                        title = line[2:].strip()
                        del lines[k]
                    break
        if not title:
            sys.exit(f"{rel}: no title (put 'title: ...' at the top, or start with '# Title')")
        date = str(meta.get("date", ""))
        try:
            datetime.date.fromisoformat(date)
        except ValueError:
            sys.exit(f"{rel}: date must look like 2026-10-08, got {date!r}")
        body = "\n".join(lines)
        summary = meta.get("summary")
        if not summary:
            # the first paragraph, as plain text
            first = re.split(r"\n\s*\n", body.strip(), maxsplit=1)[0]
            summary = re.sub(r"<[^>]+>", "", mdlite.inline(first))
            summary = html.unescape(re.sub(r"\s+", " ", summary)).strip()
            if len(summary) > 160:
                summary = summary[:157].rstrip() + "…"
        p = {"date": date, "lang": lang, "slug": meta.get("slug") or os.path.basename(path)[:-3],
             "title": title, "summary": summary, "md": body, "dir": os.path.dirname(path), "src": rel}
        for k in ("image", "author", "lede"):
            if meta.get(k):
                p[k] = meta[k]
        if meta.get("draft") is True:
            p["draft"] = True
        out.append(p)
    return out


def md_body(p, outdir):
    """The HTML of a Markdown post. Pictures next to the .md are copied
    beside the page; links starting with assets/ point at the site's assets."""
    def link(u):
        if re.match(r"^([a-z][a-z0-9+.-]*:|/|#|\{root\})", u, re.I):
            return u
        if u.startswith("assets/"):
            return "{root}" + u
        name = u.split("#")[0].split("?")[0]
        src = os.path.normpath(os.path.join(p["dir"], name))
        if name and os.path.isfile(src) and src.startswith(p["dir"] + os.sep):
            dst = os.path.join(outdir, os.path.relpath(src, p["dir"]))
            os.makedirs(os.path.dirname(dst), exist_ok=True)
            shutil.copyfile(src, dst)
        return u
    e = html.escape
    by = f'<div class="byline"><span>{e(p["author"])}</span></div>' if p.get("author") else ""
    return (f'<article>\n<header class="hero col">\n'
            f'<div class="kicker"><span><a href="{{root}}blog/" style="color:inherit">vyos-sflow blog</a></span>'
            f'<b>{e(p["date"])}</b></div>\n<h1>{e(p["title"])}</h1>\n'
            f'<p class="lede">{e(p.get("lede") or p["summary"])}</p>\n{by}</header>\n'
            f'<div class="col md">\n{mdlite.to_html(p["md"], link)}\n</div>\n</article>\n')


def post_list(posts, root):
    e = html.escape
    items = "".join(
        f'<li><time datetime="{p["date"]}">{p["date"]}</time><div><a href="{root}blog/{p["lang"]}/{p["slug"]}/" lang="{lang_tag(p["lang"])}">{e(p["title"])}</a>'
        f'<span class="lang">{lang_label(p["lang"])}</span><p lang="{lang_tag(p["lang"])}">{e(p["summary"])}</p></div></li>'
        for p in posts)
    return f'<ul class="posts">{items}</ul>'


def main():
    # a post with "draft": true is left out until it is published
    drafts = "--drafts" in sys.argv
    posts = json.loads(read("posts.json")) + md_posts()
    seen = {}
    for p in posts:
        key = (p["lang"], p["slug"])
        if key in seen:
            sys.exit(f"two posts at blog/{p['lang']}/{p['slug']}/: {seen[key]} and {p.get('src', 'posts.json')}")
        seen[key] = p.get("src", "posts.json")
    # a post goes out at 07:00 Tokyo time on its date. The site is rebuilt
    # every hour (GitHub runs scheduled jobs late or skips some), so it
    # appears with the first build after 07:00.
    tokyo = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=9)
    today = tokyo.date().isoformat()
    shown = lambda p: p["date"] < today or (p["date"] == today and tokyo.hour >= 7)
    posts = [p for p in posts if drafts or (not p.get("draft") and shown(p))]
    posts.sort(key=lambda p: p["date"], reverse=True)
    shutil.rmtree(OUT, ignore_errors=True)
    shutil.copytree(os.path.join(HERE, "assets"), os.path.join(OUT, "assets"))
    shutil.copytree(os.path.join(REPO, "docs", "images"), os.path.join(OUT, "assets", "img"))

    write("index.html", page("index.html", "vyos-sflow · sFlow traffic analysis for VyOS and Linux",
          "Local sFlow traffic analysis on the router itself: bandwidth, top talkers and flow records in a web "
          "dashboard or a terminal view over SSH. One binary for VyOS and Linux, deployed in 30 seconds.",
          read("pages", "home.html").replace("{posts}", post_list(posts[:5], "{root}")), "home",
          jsonld={"@context": "https://schema.org", "@type": "WebSite",
                  "name": "vyos-sflow", "url": SITE,
                  "description": "Local sFlow traffic analysis for VyOS and Linux."}))
    write("blog/index.html", page("blog/index.html", "Blog · vyos-sflow",
          "Articles about sFlow traffic analysis on VyOS and Linux, and about vyos-sflow.",
          read("pages", "blog.html").replace("{posts}", post_list(posts, "{root}")), "blog"))
    # served for any missing path, so links start from the site root
    write("404.html", page("404.html", "Page not found · vyos-sflow", "The page was not found.",
          read("pages", "404.html"), root="/vyos-sflow/"))
    by_slug = {}
    for p in posts:
        by_slug.setdefault(p["slug"], []).append(p)
    def alternates(p):
        sibs = sorted(by_slug[p["slug"]], key=lambda q: q["lang"])
        out = [(lang_tag(q["lang"]), f'{SITE}blog/{q["lang"]}/{q["slug"]}/') for q in sibs]
        en = next((q for q in sibs if q["lang"] == "en"), None)
        if en:
            out.append(("x-default", f'{SITE}blog/en/{en["slug"]}/'))
        return out
    for p in posts:
        rel = f'blog/{p["lang"]}/{p["slug"]}/index.html'
        body = (md_body(p, os.path.dirname(os.path.join(OUT, rel))) if "md" in p
                else read("posts", p["lang"], p["slug"] + ".html"))
        sibs = {q["lang"]: q for q in by_slug[p["slug"]]}
        switch = "".join(
            f'<a href="{{root}}blog/{l}/{p["slug"]}/" lang="{lang_tag(l)}" hreflang="{lang_tag(l)}"'
            f'{" aria-current=\"true\"" if l == p["lang"] else ""}>{SWITCH_LABEL.get(l, l)}</a> '
            for l in LANG_ORDER if l in sibs)
        body += f'<nav class="lang-switch col" aria-label="Language">{switch}</nav>\n'
        img = p.get("image", "assets/img/screenshots/vyos/web-overview.png")
        write(rel, page(rel, p["title"] + " · vyos-sflow", p["summary"], body,
                        "blog", img, "article", p["lang"],
                        alternates=alternates(p),
                        jsonld={"@context": "https://schema.org", "@type": "BlogPosting",
                                "headline": p["title"], "description": p["summary"],
                                "inLanguage": lang_tag(p["lang"]),
                                "datePublished": p["date"],
                                "author": {"@type": "Organization", "name": "vyos-sflow developers",
                                           "url": "https://github.com/githubflyideas/vyos-sflow"},
                                "publisher": {"@type": "Organization", "name": "vyos-sflow",
                                              "url": SITE},
                                "image": SITE + img,
                                "mainEntityOfPage": {"@type": "WebPage",
                                                     "@id": f'{SITE}blog/{p["lang"]}/{p["slug"]}/'}}))

    e = html.escape
    entries = "".join(
        f'<entry><title>{e(p["title"])}</title><link href="{SITE}blog/{p["lang"]}/{p["slug"]}/"/>'
        f'<id>{SITE}blog/{p["lang"]}/{p["slug"]}/</id><updated>{p["date"]}T00:00:00Z</updated>'
        f'<summary>{e(p["summary"])}</summary><author><name>vyos-sflow developers</name></author></entry>'
        for p in posts)
    updated = posts[0]["date"] if posts else "2026-01-01"
    write("blog/feed.xml", f'<?xml version="1.0" encoding="utf-8"?>\n<feed xmlns="http://www.w3.org/2005/Atom">'
          f'<title>vyos-sflow blog</title><link href="{SITE}blog/"/><link rel="self" href="{SITE}blog/feed.xml"/>'
          f'<id>{SITE}blog/</id><updated>{updated}T00:00:00Z</updated>{entries}</feed>\n')
    def sm_url(u, d, p=None):
        alt = ""
        if p:
            alt = "".join(f'<xhtml:link rel="alternate" hreflang="{h}" href="{a}"/>' for h, a in alternates(p))
        return f"<url><loc>{SITE}{u}</loc><lastmod>{d}</lastmod>{alt}</url>\n"
    write("sitemap.xml", '<?xml version="1.0" encoding="UTF-8"?>\n'
          '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" '
          'xmlns:xhtml="http://www.w3.org/1999/xhtml">\n'
          + sm_url("", updated) + sm_url("blog/", updated)
          + "".join(sm_url(f'blog/{p["lang"]}/{p["slug"]}/', p["date"], p) for p in posts) + "</urlset>\n")
    write("robots.txt", f"User-agent: *\nAllow: /\nSitemap: {SITE}sitemap.xml\n")
    # IndexNow key file: proves site ownership to Bing/Yandex/etc.
    write("4342a6561a53416c9d759c051dfe826b.txt", "4342a6561a53416c9d759c051dfe826b\n")
    write(".nojekyll", "")
    print(f"built {OUT}: {len(posts)} posts" + (" (drafts included)" if drafts else ""))


if __name__ == "__main__":
    main()
