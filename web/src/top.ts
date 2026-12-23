// A tap on the clock of an iPhone scrolls the page up, and only the page: not a box in it, which
// is what the library is. So the page is made a little taller than the screen (see style.css) and
// rests that far down. When it goes up without a finger on it, that was the tap, and the library
// follows. Other phones have no such tap.

const GAP = 2; // pixels, as in style.css

const locked = () => document.body.hasAttribute("data-scroll-lock"); // a window is open
const typing = () => !!document.activeElement?.matches("input, textarea, [contenteditable]"); // the keyboard moves the page too

function up() {
  const box = document.querySelector(".scroller");
  if (!box) return;
  const near = 3 * box.clientHeight;
  if (box.scrollTop > near) box.scrollTop = near; // thousands of pictures would take long
  box.scrollTo({ top: 0, behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
}

export function tapToTop() {
  if (!CSS.supports("-webkit-touch-callout", "none")) return; // only iPhones and iPads have it
  let ready = false, touching = false, lifted = 0, timer = 0;
  const rest = () => {
    clearTimeout(timer);
    timer = window.setTimeout(() => {
      if (touching || locked() || typing()) return; // the next touch tries again
      scrollTo(0, GAP);
      ready = scrollY > 0;
    }, 300);
  };
  const touch = (e: TouchEvent) => {
    touching = e.touches.length > 0;
    if (touching) return;
    lifted = performance.now();
    rest();
  };
  document.addEventListener("scroll", () => {
    if (locked()) { ready = false; return; }
    if (scrollY > 0 && scrollY <= GAP) return;
    if (ready && scrollY <= 0 && !touching && !typing() && performance.now() - lifted > 300) up();
    ready = false;
    rest();
  }, { passive: true });
  for (const t of ["touchstart", "touchend", "touchcancel"] as const) document.addEventListener(t, touch, { capture: true, passive: true });
  document.addEventListener("focusout", rest);
  addEventListener("resize", rest);
  addEventListener("pageshow", rest);
  rest();
}
