import { readFileSync, readdirSync } from "node:fs"
import { CustomType } from "./gleam.mjs"
import * as routes from "./routes.mjs"

// Inspect the constructors actually exported by Gleam. A hand-written list
// of expected routes alone would keep passing if a new route was forgotten.
export function missing_examples(examples) {
    const remaining = new Set(Object.values(routes).filter(value =>
        typeof value === "function" && value.prototype instanceof CustomType))
    if (!remaining.size) throw new Error("No Gleam route constructors found")
    function visit(value) {
        if (!(value instanceof CustomType)) return
        remaining.delete(value.constructor)
        Object.values(value).forEach(visit)
    }
    for (const route of examples) visit(route)
    return [...remaining].map(type => type.name).sort().join(", ")
}

// Catch literal page links that would bypass the typed components altogether.
export function hardcoded_links() {
    const errors = []
    const link = /\.(?:href\(\s*|attribute\(\s*"(?:href|data-route)"\s*,\s*)"\/(?!\/|api\/|static\/)/g
    for (const file of readdirSync("src", { recursive: true })) {
        if (!file.endsWith(".gleam")) continue
        const code = readFileSync("src/" + file, "utf8").replace(/^\s*\/\/.*$/gm, "")
        for (const match of code.matchAll(link)) {
            errors.push(file + ": " + code.slice(match.index).split(")")[0] + ")")
        }
    }
    return errors.join("\n")
}
