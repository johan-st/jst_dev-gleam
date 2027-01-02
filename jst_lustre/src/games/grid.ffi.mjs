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


// Arrow keys move the ghost in screen space, independent of the seat.
export function direction(dx, dy) {
    const field = document.getElementById("grid-field")
    const sign = field?.dataset.seat === "pink" ? -1 : 1
    return matchMedia("(orientation: portrait)").matches
        ? [-dy * sign, dx * sign] : [dx * sign, dy * sign]
}
