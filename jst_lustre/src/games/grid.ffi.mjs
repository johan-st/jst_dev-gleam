// Only DOM pointer capture and viewport conversion live here. The selected
// tool, preview location and network all belong to the Lustre model.
export function fieldPoint(event, width, height) {
    const target = event.currentTarget
    const field = document.getElementById("grid-field")
    if (!field || event.isPrimary === false || event.button > 0) return ["ignore", 0, 0]
    if (event.type === "pointerdown") {
        target.setPointerCapture(event.pointerId)
        return ["ignore", 0, 0]
    }
    if (event.type !== "click" && !target.hasPointerCapture(event.pointerId)) {
        return ["ignore", 0, 0]
    }
    const {clientX: x, clientY: y} = event
    const handle = target.getBoundingClientRect()
    if (event.type !== "click" && x >= handle.left && x <= handle.right &&
        y >= handle.top && y <= handle.bottom) return ["tray", 0, 0]
    const rect = field.getBoundingClientRect()
    const u = (x - rect.left) / rect.width
    const v = (y - rect.top) / rect.height
    const [a, b] = matchMedia("(orientation: portrait)").matches ? [1 - v, u] : [u, v]
    const reverse = field.dataset.seat === "pink"
    return ["field", Math.round((reverse ? 1 - a : a) * width),
        Math.round((reverse ? 1 - b : b) * height)]
}

// Capture the original button. Lustre owns the gesture (including the
// hold deadline and chosen field), even while a snapshot moves other pins.
export function beginPress(e) {
    const button = e.currentTarget
    const frame = button.closest(".grid-frame")
    if (!frame || !e.isPrimary || e.button !== 0) return [0, -1, 0, 0, 0, 0, false]
    button.setPointerCapture(e.pointerId)
    const clean = new AbortController()
    const options = {signal: clean.signal}
    const stop = () => {
        clean.abort()
        button.dispatchEvent(new PointerEvent("gridcancel", {pointerId: e.pointerId}))
    }
    const finish = event => {
        if (e.pointerId === event.pointerId) clean.abort()
    }
    window.addEventListener("pointerup", finish, options)
    window.addEventListener("pointercancel", finish, options)
    window.addEventListener("blur", stop, options)
    window.addEventListener("resize", stop, options)
    document.addEventListener("visibilitychange", stop, options)
    const rect = frame.getBoundingClientRect()
    const x = e.clientX - rect.left, y = e.clientY - rect.top
    const left = Math.min(rect.width - 118, Math.max(118, x))
    const down = y < rect.height / 2
    const top = down ? Math.min(y + 48, rect.height - 116) : Math.max(y - 48, 116)
    return [Math.round(e.timeStamp * 1000), e.pointerId, Math.round(e.clientX),
        Math.round(e.clientY), Math.round(left), Math.round(top), down]
}

export function pointerSample(e, width, height) {
    const [where, x, y] = fieldPoint(e, width, height)
    let field = ""
    if (e.type === "pointermove" && where !== "ignore") {
        for (const zone of document.querySelectorAll("#grid-arena [data-upgrade]")) {
            const r = zone.getBoundingClientRect()
            if (e.clientX >= r.left - 3 && e.clientX <= r.right + 3 &&
                e.clientY >= r.top - 3 && e.clientY <= r.bottom + 3) {
                field = zone.dataset.upgrade
                break
            }
        }
    }
    return [e.pointerId, Math.round(e.clientX), Math.round(e.clientY),
        where === "field" ? x : -1, where === "field" ? y : -1, field]
}

export function afterHold(callback) {
    window.setTimeout(callback, 440)
}

// Arrow keys move the ghost in screen space, independent of the seat.
export function direction(dx, dy) {
    const field = document.getElementById("grid-field")
    const sign = field?.dataset.seat === "pink" ? -1 : 1
    return matchMedia("(orientation: portrait)").matches
        ? [-dy * sign, dx * sign] : [dx * sign, dy * sign]
}
