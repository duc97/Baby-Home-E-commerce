const SIZE = 72;

/**
 * Sends a copy of the product photo from where it was added to the header's cart link
 * (`data-cart-target`), then nudges the link. The photo is the one in the nearest
 * `data-fly-source` (the card or the gallery the button belongs to), else the first on the page,
 * else a coral dot. Nothing happens for visitors who ask for reduced motion or when the link
 * is not on screen.
 */
export function flyToCart(from: HTMLElement) {
  const target = document.querySelector<HTMLElement>("[data-cart-target]");
  if (!target || matchMedia("(prefers-reduced-motion: reduce)").matches) return;

  const photo =
    from.closest("[data-fly-source]")?.querySelector("img") ??
    document.querySelector<HTMLImageElement>("[data-fly-source] img");
  const start = (photo ?? from).getBoundingClientRect();
  const end = target.getBoundingClientRect();
  const dx = end.left + end.width / 2 - (start.left + start.width / 2);
  const dy = end.top + end.height / 2 - (start.top + start.height / 2);

  const flyer = document.createElement("div");
  flyer.setAttribute("aria-hidden", "true");
  Object.assign(flyer.style, {
    position: "fixed",
    zIndex: "100",
    pointerEvents: "none",
    width: `${SIZE}px`,
    height: `${SIZE}px`,
    left: `${start.left + start.width / 2 - SIZE / 2}px`,
    top: `${start.top + start.height / 2 - SIZE / 2}px`,
    borderRadius: "9999px",
    border: "3px solid #fff",
    boxShadow: "0 8px 22px rgba(196,150,120,.35)",
    background: photo?.currentSrc ? `center / cover url("${photo.currentSrc}")` : "#e8836f",
  });
  document.body.append(flyer);

  const flight = flyer.animate(
    [
      { transform: "translate(0, 0) scale(1)", opacity: 1 },
      {
        transform: `translate(${dx * 0.55}px, ${dy * 0.55 - 90}px) scale(.7)`,
        opacity: 1,
        offset: 0.55,
      },
      { transform: `translate(${dx}px, ${dy}px) scale(.2)`, opacity: 0.5 },
    ],
    { duration: 700, easing: "cubic-bezier(.4, 0, .2, 1)" },
  );
  flight.onfinish = () => {
    flyer.remove();
    target.animate(
      [{ transform: "scale(1)" }, { transform: "scale(1.14)" }, { transform: "scale(1)" }],
      { duration: 320, easing: "ease-out" },
    );
  };
}
