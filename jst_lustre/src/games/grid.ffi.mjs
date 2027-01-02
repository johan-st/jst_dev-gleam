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
    return ["field", Math.round((x - rect.left) * width / rect.width),
        Math.round((y - rect.top) * height / rect.height)]
}
