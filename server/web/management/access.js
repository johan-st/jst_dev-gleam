const byId = id => document.getElementById(id)
const token = byId("token")
if (token) {
  // Fragments stay out of request URLs, access logs and referrers.
  function readToken() {
    token.value = location.hash.slice(1)
    history.replaceState(null, "", "/join")
    byId("register").disabled = !token.value
    byId("missing").hidden = !!token.value
  }
  readToken()
  window.addEventListener("hashchange", readToken)
}

const link = byId("link")
if (link) {
  link.value = new URL(link.value, location.origin).href
  byId("copy").onclick = async () => {
    try {
      await navigator.clipboard.writeText(link.value)
      byId("copied").textContent = "Copied."
    } catch {
      link.select()
      byId("copied").textContent = "Copy the selected link."
    }
  }
}

const search = byId("search")
if (search) search.oninput = () => {
  const query = search.value.trim().toLowerCase()
  for (const row of document.querySelectorAll("[data-person]")) {
    row.hidden = !row.querySelector(".identity").textContent.toLowerCase().includes(query)
  }
  byId("empty").hidden = !!document.querySelector("[data-person]:not([hidden])")
}

const builder = byId("builder")
if (builder) {
  const trigger = byId("new-role")
  trigger.onclick = byId("cancel").onclick = () => {
    builder.hidden = !builder.hidden
    trigger.setAttribute("aria-expanded", String(!builder.hidden))
    if (builder.hidden) trigger.focus()
    else builder.elements.role.focus()
  }
}
