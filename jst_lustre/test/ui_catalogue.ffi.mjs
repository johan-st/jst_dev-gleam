import { readFileSync, readdirSync } from "node:fs"

const source = path => readFileSync("src/" + path, "utf8").replace(/^\s*\/\/.*$/gm, "")

// Gleeunit runs this in Node. Check the real examples, not a second registry.
export function missing_examples() {
    const shared = source("view/ui.gleam")
    const gallery = source("jst_lustre.gleam").split("fn view_ui_components(")[1].split(/\n(?:pub )?fn /)[0]
    const examples = new Set([...gallery.matchAll(/\bui\.(\w+)\s*\(/g)].map(match => match[1]))
    const components = shared.matchAll(/^pub fn (\w+)\([^{}]*?\)\s*->\s*Element\(/gm)
    return [...components].map(match => match[1]).filter(name => !examples.has(name)).join(", ")
}

// Existing screens still contain some native controls. Lower these counts
// when moving them into view/ui. A new page starts at zero.
const legacy = new Map([
    ["games/board.gleam", 1],
    ["jst_lustre.gleam", 23],
    ["view/page/hnefatafl.gleam", 4],
    ["view/page/url_list.gleam", 2],
])

export function unshared_controls() {
    const errors = []
    for (const file of readdirSync("src", { recursive: true })) {
        const path = file.replaceAll("\\", "/")
        if (!path.endsWith(".gleam") || path === "view/ui.gleam") continue
        const code = source(path)
        const html = code.match(/^import lustre\/element\/html(?: as (\w+))?/m)
        if (!html) continue
        const tag = new RegExp("\\b" + (html[1] ?? "html") + "\\.(button|input|label|textarea|select|option|details|summary|table|form|dialog)\\s*\\(", "g")
        const count = [...code.matchAll(tag)].length
        if (count > (legacy.get(path) ?? 0)) errors.push(path + " uses extra native controls. Extend view/ui and /ui-components.")
    }
    return errors.join("\n")
}
