// Opens the files of a link one at a time, and shows a video once it is ready.
const links = [...document.querySelectorAll(".wall a")], box = document.querySelector("dialog");

if (box) {
  const stage = box.querySelector(".stage"), [before, after] = box.querySelectorAll("nav button"), save = box.querySelector(".corner a");
  let at = 0;
  const show = (n) => {
    at = n;
    const a = links[n], video = "video" in a.dataset, wait = "wait" in a.dataset;
    const e = document.createElement(wait ? "p" : video ? "video" : "img");
    if (wait) e.textContent = "This video is being made ready. Try again in a moment.";
    else if (video) Object.assign(e, { controls: true, autoplay: true, playsInline: true, poster: a.querySelector("img").src });
    if (!wait) e.src = a.href;
    stage.replaceChildren(e);
    before.disabled = n === 0;
    after.disabled = n === links.length - 1;
    save.hidden = !a.dataset.original;
    if (a.dataset.original) save.href = a.dataset.original;
    for (const next of [links[n + 1], links[n - 1]]) if (next && !("video" in next.dataset)) new Image().src = next.href; // ready before it is asked for
  };
  const go = (d) => { if (links[at + d]) show(at + d); };
  links.forEach((a, n) => a.addEventListener("click", (e) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    show(n);
    box.showModal();
    history.pushState(1, ""); // so Back closes it
  }));
  box.addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (b?.dataset.go) go(Number(b.dataset.go));
    else if (b) box.close();
  });
  box.addEventListener("close", () => { stage.replaceChildren(); links[at].focus(); if (history.state) history.back(); });
  addEventListener("popstate", () => { if (box.open) box.close(); });
  addEventListener("keydown", (e) => {
    if (!box.open || e.target.closest("video")) return;
    if (e.key === "ArrowRight") go(1);
    if (e.key === "ArrowLeft") go(-1);
  });
  let x = 0, y = 0;
  stage.addEventListener("pointerdown", (e) => { x = e.clientX; y = e.clientY; });
  stage.addEventListener("pointerup", (e) => {
    const dx = e.clientX - x;
    if (e.pointerType !== "mouse" && Math.abs(dx) > 60 && Math.abs(dx) > 1.5 * Math.abs(e.clientY - y) && (visualViewport?.scale ?? 1) < 1.05) go(dx < 0 ? 1 : -1);
  });
}

// Some videos are still being made: look again now and then.
const waiting = document.querySelectorAll("[data-wait]").length;
if (waiting) {
  const look = setInterval(async () => {
    if (document.hidden || box?.open) return;
    const r = await fetch(location.href).catch(() => null);
    if (r?.ok && (await r.text()).split("data-wait").length - 1 < waiting) { clearInterval(look); location.reload(); }
  }, 5000);
}
