import { Ok, Error } from "./gleam.mjs";
import { report, watchErrors } from "./diagnostics.ffi.mjs";

// The standalone Lustre development server has no release metadata.
export function release_info() {
    const { build, version } = document.documentElement.dataset
    return [build || "local", version || "development"]
}

export function close_site_socket(socket) {
    socket.close()
}

// The DOM handles focus only. Lustre owns selection and disclosure state.
export function focus_leaves(event) {
    return !event.currentTarget.contains(event.relatedTarget)
}

export function focus_element(id) {
    document.getElementById(id)?.focus({ preventScroll: true })
}

// Activate the actual link so arrow keys share Enter's Modem navigation.
export function activate_tab(id) {
    const link = document.getElementById(id)
    link?.focus({ preventScroll: true })
    link?.click()
}

let pressedAnchor

// Return a route only on primary press. Modem still handles keyboard clicks
// and history. Let the browser open modified clicks in a separate tab.
export function pressed_link(event) {
    const previous = pressedAnchor
    pressedAnchor = undefined
    const link = event.target.closest?.("a[href], [data-route]")
    if (!link) return ""
    if (link.target || link.hasAttribute("download")) {
        // Leave the native action intact and keep Modem's document click
        // handler from pushing an API URL into the SPA's history.
        if (event.type === "click") event.stopPropagation()
        return ""
    }
    const href = link.getAttribute("href") || link.dataset.route
    if (!href || !URL.canParse(href, location.href)) return ""
    const target = new URL(href, location.href)
    if (target.origin !== location.origin) return ""
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        event.stopPropagation()
        return ""
    }
    if (event.type === "click") {
        // A fast click can arrive before the queued Modem push updates the URL.
        if ((event.detail && previous === link) || (target.href === location.href && !target.hash)) {
            event.preventDefault()
            event.stopPropagation()
        }
        return ""
    }
    if (target.hash || !href.startsWith("/")) return ""
    pressedAnchor = link
    return target.pathname + target.search
}

// Phos is a same-origin app with its own History API. Keep the one public
// history entry in the parent and the protected frame on /dashboard/frame.
export function watch_dashboard(navigate) {
    document.addEventListener("load", event => {
        const frame = event.target
        if (!frame.matches?.("iframe[data-phos]")) return
        const child = frame.contentWindow
        if (!frame.contentDocument || child.location.pathname !== "/dashboard/frame") return
        const active = () => frame.isConnected && frame.contentWindow === child
        const history = child.history
        // Filters refine the current entry. A trace, span or event is a
        // destination the user can return from.
        const filtersOnly = url => {
            const before = new URL(child.location.href)
            return ["trace_id", "span_id", "event_ix"].every(key =>
                before.searchParams.get(key) === url.searchParams.get(key))
        }
        history.pushState = (state, title, href) => {
            if (!active()) return
            const url = new URL(href, child.location.href)
            if (url.origin !== location.origin || url.pathname.startsWith("/dashboard/")) return
            if (url.pathname !== "/dashboard") {
                navigate(url.pathname + url.search + url.hash, false)
                return
            }
            const replace = filtersOnly(url)
            history.replaceState(state, title, "/dashboard/frame" + url.search)
            navigate(location.pathname + url.search, replace)
        }

        // Phos handles its own trace links. Plain links, including its Home
        // link, must leave the iframe. Keep native new-tab and download actions.
        function routeLink(e) {
            const link = e.target.closest?.("a[href]")
            if (!active() || !link || (link.target && link.target !== "_self") ||
                link.hasAttribute("download") || e.defaultPrevented ||
                e.button !== 0 || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return
            const url = new URL(link.href)
            if (url.origin !== location.origin || url.pathname.startsWith("/dashboard/")) return
            if (url.pathname === "/dashboard" && url.search) {
                // Let Phos consume the click first. A plain anchor still
                // belongs to the parent if Phos has no handler for it.
                if (e.type === "click") {
                    e.preventDefault()
                    navigate(location.pathname + url.search, filtersOnly(url))
                }
                return
            }
            e.preventDefault()
            if (e.type === "mousedown" || !e.detail) navigate(url.pathname + url.search + url.hash, false)
        }
        child.document.addEventListener("mousedown", routeLink)
        child.document.addEventListener("click", routeLink)
        sync_dashboard()
    }, true)
}

// Back/Forward should update the existing dashboard without reconnecting it.
export function sync_dashboard() {
    const frame = document.querySelector("iframe[data-phos]")
    if (!frame?.contentDocument) return
    const child = frame.contentWindow
    if (child.location.pathname !== "/dashboard/frame" || child.location.search === location.search) return
    child.history.replaceState(null, "", "/dashboard/frame" + location.search)
    child.dispatchEvent(new child.PopStateEvent("popstate"))
}

// The HttpOnly session cookie is shared across tabs. Send only a wake-up,
// never a user ID, token or set of permissions.
let sessionChannel
export function watch_session(changed) {
    watchErrors()
    if (typeof BroadcastChannel !== "undefined") {
        sessionChannel?.close()
        sessionChannel = new BroadcastChannel("jst.dev.session")
        sessionChannel.onmessage = () => changed()
    }
    window.addEventListener("pageshow", event => {
        if (event.persisted) changed()
    })
}

export function notify_session() {
    sessionChannel?.postMessage(null)
}

// A private feed lives only while Users & roles is open. The browser
// reconnects on transport interruption and receives a fresh projection.
let directory
export function stop_access() {
    directory?.close()
    directory = undefined
}
export function watch_access(tab, receive, failed) {
    stop_access()
    const source = new EventSource("/admin/users/live?tab=" + encodeURIComponent(tab))
    directory = source
    source.onmessage = event => receive(event.data)
    source.addEventListener("denied", () => {
        source.close()
        failed(true)
    })
    source.onerror = () => {
        if (directory === source) report("access_feed_failed")
        if (source.readyState === EventSource.CLOSED) failed(false)
    }
}

// A pasted invitation can change only the fragment of an already-open page.
export function strip_invite() {
    if (location.hash) history.replaceState(null, "", "/join")
}

// Report clipboard failures so a read-only field can still be copied by hand.
export async function copy_field(id, value, done) {
    const field = document.getElementById(id)
    if (!field) return done(false)
    try {
        await navigator.clipboard.writeText(value)
        done(true)
    } catch {
        field.focus()
        field.select()
        done(false)
    }
}

/**
 * Stores a string value in the browser's local storage under the specified key.
 *
 * @param {string} key - The key under which the value will be stored.
 * @param {string} value - The string value to store.
 */
export function localstorage_set(key, value) {
    localStorage.setItem(key, value)
}

/**
 * Retrieves a value from localStorage by key, returning a result object.
 *
 * If the key exists and its value is not null, returns an {@link Ok} containing the value.
 * If the key does not exist or its value is null, returns an {@link Error} with {@link undefined}.
 *
 * @param {string} key - The key to look up in localStorage.
 * @returns {Ok<string> | Error<undefined>} Result object indicating success or failure.
 */
export function localstorage_get(key) {
    const value = localStorage.getItem(key)
    if (value === null) {
        return new Error(undefined)
    }
    return new Ok(value)
}

/**
 * Parses a JSON-formatted string into a JavaScript object.
 *
 * @param {string} value - The JSON string to parse.
 * @returns {any} The resulting JavaScript object.
 *
 * @throws {SyntaxError} If {@link value} is not valid JSON.
 */
export function string_to_dynamic(value) {
    try {
        return JSON.parse(value)
    } catch (_e) {
        return undefined
    }
}

/**
 * Copies text to the clipboard using the browser's clipboard API.
 *
 * @param {string} text - The text to copy to clipboard.
 * @param {(copied: boolean) => void} [done] - Optional completion callback.
 */
export function clipboard_copy(text, done) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(
            () => done?.(true),
            () => done?.(false),
        );
        return;
    }
    // Fallback for non-secure contexts or unsupported clipboard API
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    try {
        const copied = document.execCommand('copy');
        done?.(copied);
    } catch {
        done?.(false);
    } finally {
        document.body.removeChild(ta);
    }
}

/**
 * Sets a timeout to call the provided callback function after the specified delay.
 *
 * @param {function} callback - The function to call after the delay.
 * @param {number} delay - The delay in milliseconds.
 */
export function set_timeout(callback, delay) {
    setTimeout(callback, delay);
}

/**
 * Focuses and selects an HTML element by its ID.
 *
 * @param {string} elementId - The ID of the element to focus and select.
 */
export function focus_and_select_element(elementId) {
    setTimeout(() => {
        const element = document.getElementById(elementId);
        if (element) {
            element.focus();
            element.select();
        }
    }, 0);
}
