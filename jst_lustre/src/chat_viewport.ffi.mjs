// Read geometry only after Lustre has committed the frame. The server owns
// the read position. Never infer sequence distances from journal numbers.
export function observeThread(view) {
  const { signal } = view.controller;
  let room, initial = true, more = false, previousTop, previousAway;
  let frame, jumpTarget, lastRead = "", lastAt = -Infinity, later;
  const cancelMeasure = () => {
    if (frame !== undefined) cancelAnimationFrame(frame);
    frame = undefined;
  };
  const schedule = () => {
    if (signal.aborted || frame !== undefined) return;
    frame = requestAnimationFrame(() => {
      frame = requestAnimationFrame(() => {
        frame = undefined;
        if (!signal.aborted) measure();
      });
    });
  };
  const observe = new ResizeObserver(schedule);
  let attached;
  signal.addEventListener("abort", () => {
    cancelMeasure();
    observe.disconnect();
    clearTimeout(later);
  }, {once:true});
  for (const event of ["focus", "visibilitychange", "scroll", "resize", "load"]) {
    window.addEventListener(event, schedule, {capture:true, passive:true, signal});
  }

  function acknowledge(seq, explicit) {
    if (!seq || view.socket?.readyState !== WebSocket.OPEN || document.hidden || !document.hasFocus()) return;
    const now = performance.now();
    // Batch scroll events and limit duplicate receipts while waiting for the server.
    const wait = (seq === lastRead ? 1800 : 240) - (now - lastAt);
    if (!explicit && wait > 0) {
      clearTimeout(later);
      later = setTimeout(schedule, wait + 10);
      return;
    }
    view.socket.send(JSON.stringify({kind:"read", text:seq}));
    lastRead = seq;
    lastAt = now;
  }

  function measure() {
    const thread = document.querySelector('[data-ui="chat-thread"]');
    const log = thread?.querySelector('[role="log"]');
    if (!room || !log?.clientHeight || thread.dataset.filtered === "true") return;
    if (attached !== log) {
      observe.disconnect();
      observe.observe(log);
      attached = log;
    }
    const bounds = log.getBoundingClientRect();
    const row = id => log.querySelector('[data-seq="' + CSS.escape(id) + '"]');
    const opening = initial || jumpTarget === "room";
    const target = jumpTarget === "room" ? undefined : jumpTarget;
    if (opening && !target) {
      if (room.first) {
        const first = row(room.first);
        if (!first) return;
        log.scrollTop += first.getBoundingClientRect().top - bounds.top;
      } else {
        log.scrollTop = 0;
      }
    }
    initial = false;
    jumpTarget = undefined;
    if (target === "latest") {
      log.scrollTop = 0;
      if (Math.abs(log.scrollTop) <= 2) acknowledge(room.latest, true);
    } else if (target) {
      const item = row(target);
      if (item) {
        item.querySelector("button")?.focus({preventScroll:true});
        const rect = item.getBoundingClientRect();
        log.scrollTop += rect.top - bounds.top - Math.max(0, (bounds.height - rect.height)/2);
        if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
          item.animate([{backgroundColor:"rgb(20 184 166 / .28)"},{backgroundColor:"transparent"}], 1250);
        }
      }
    }

    const top = log.scrollTop;
    const distance = log.scrollHeight - log.clientHeight + top;
    if (more && !opening && !target && top < previousTop - 1 && distance < 96) view.receive("earlier");
    previousTop = top;
    const first = room.first && row(room.first);
    const skipped = first && first.getBoundingClientRect().bottom <= bounds.top;
    const away = Math.abs(top) > 3 || !!skipped;
    if (away !== previousAway) {
      previousAway = away;
      view.receive(JSON.stringify({kind:"viewport", away}));
    }
    if (target || !first || skipped || document.hidden || !document.hasFocus()) return;
    const ceiling = Math.max(0, bounds.top);
    const floor = Math.min(innerHeight, bounds.bottom);
    let read = "";
    // The log is reverse flex. Stop at the first unread row whose end is
    // still below the viewport, including the end of an oversized message.
    for (let item = first; item; item = item.previousElementSibling) {
      if (!item.querySelector("[data-incoming]")) continue;
      const rect = item.getBoundingClientRect();
      if (rect.bottom <= ceiling || rect.bottom > floor + 1) break;
      read = item.dataset.seq;
    }
    acknowledge(read, false);
  }

  return {
    update(next, hasMore) {
      room = next;
      more = !!hasMore;
      schedule();
    },
    jump(seq) {
      // Leaving a message link restores the ordinary room view. Only the
      // explicit Latest button can also acknowledge skipped unread messages.
      if (seq === "room" && jumpTarget === "latest") return;
      jumpTarget = seq;
      // An earlier scroll or snapshot can have a measurement due before
      // Lustre draws the linked row. Start the render wait from this jump.
      if (seq) cancelMeasure();
      schedule();
    }
  };
}
