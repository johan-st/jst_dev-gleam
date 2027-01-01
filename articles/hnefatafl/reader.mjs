import {readFileSync as read, writeFileSync as save} from "node:fs"
import {strict as assert} from "node:assert"
import {ArticleV1, can_view} from "../../jst_lustre/build/dev/javascript/jst_lustre/article.mjs"
import {Unauthenticated} from "../../jst_lustre/build/dev/javascript/jst_lustre/session.mjs"
import {toList} from "../../jst_lustre/build/dev/javascript/jst_lustre/gleam.mjs"
import {None} from "../../jst_lustre/build/dev/javascript/gleam_stdlib/gleam/option.mjs"
import {fragment,to_string} from "../../jst_lustre/build/dev/javascript/lustre/lustre/element.mjs"
import {view_article_page} from "../../jst_lustre/build/dev/javascript/jst_lustre/view/page/article.mjs"
const all = JSON.parse(read('articles/hnefatafl/series.json','utf8'))
const slugs = all.map(a=>a.slug)
assert.equal(new Set(slugs).size,7)
assert.equal(new Set(all.map(a=>a.id)).size,7)
const pages = []
const css=read("build/tafl-series/compiled/jst_lustre.min.css","utf8")
const none = new None(), noop=()=>null
for (const a of all) {
    const path='articles/hnefatafl/'+a.slug+'.md'

    const text=read(path,'utf8').replaceAll('\r\n','\n').trimEnd()
    const [head,sub,intro,...body]=text.split('\n\n')
    assert.ok(head.startsWith('# ') && sub && intro && body.length)
    const game = new ArticleV1(a.id,a.slug,1,"johan-st",toList(a.tags),none,head.slice(2),sub,intro,body.join('\n\n'),none,"draft-owner")
    const session=new Unauthenticated()
    assert.equal(can_view(game,session),false)
    const html = to_string(fragment(view_article_page(game,session,noop,noop,noop,noop,noop,noop,none)))
    assert.ok(html.includes('not published'))
    assert.ok(html.includes('article-title-'+a.slug))
    const h2s=text.match(/^## /gm)?.length||0
    assert.equal((html.match(/<h2 /g)||[]).length,h2s+1)
    assert.equal((html.match(/<pre /g)||[]).length,(text.match(/^```/gm)||[]).length/2)
    const links=[...text.matchAll(/\[[^\]\n]+\]\(([^)]+)\)/g)].map(m=>m[1])
    assert.deepEqual([...html.matchAll(/href="([^"]+)"/g)].map(m=>m[1]),links)
    for (const url of links) assert.ok(url.startsWith("https://") || ["/games/hnefatafl","/article/distributed-blog","/article/nats-all-the-way-down",...slugs.map(s=>"/article/"+s)].includes(url),url)
    for (const dest of (a===all[0]? slugs.slice(1):[slugs[0]])) assert.ok(links.includes("/article/"+dest))
    const linked=html.replace(/href="(\/[^"]+)"/g,(match,url)=>'href="'+(slugs.includes(url.slice(9))?'#'+url.slice(9):'https://jst.dev'+url)+'"')
    pages.push('<section class="py-6 sm:py-8 md:py-10" id="'+a.slug+'">'+linked+'</section>')
    console.log(a.slug, text.split(/\s+/).length, 'words',links.length,'links',h2s,'sections')
}
if(pages.length===7) {
 const reader='<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Hnefatafl • jst.dev</title><style>'+css+'</style><body class="bg-zinc-900 text-zinc-100"><main class="mx-auto px-4 sm:px-6 md:px-10 max-w-screen-md">'+pages.join('<hr class="border-zinc-700 my-8">')+'</main></body></html>'
 for(const slug of slugs) assert.ok(reader.includes('href="#'+slug+'"'))
 save("build/tafl-series/Hnefatafl.html",reader)
}
