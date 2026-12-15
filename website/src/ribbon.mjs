// Interpolate the two edges of a ribbon in the plane of the hero.
// Static SVG keeps the illustration sharp without running a canvas on the page.
export function ribbon() {
  const layers = [
    [[-5, 42, 238, 52, 252, 385, 720, 366, 1024, 355, 1164, 76, 1445, 94],
     [-5, 314, 204, 238, 292, 114, 720, 390, 1089, 530, 1200, 86, 1445, 320]],
    [[-5, 151, 138, 60, 384, 330, 720, 374, 1035, 443, 1220, 28, 1445, 40],
     [-5, 277, 220, 353, 356, 86, 720, 343, 1060, 558, 1200, 103, 1445, 196]],
  ];
  const paths = layers.map(([start, end], layer) => {
    const count = layer ? 32 : 58;
    return Array.from({ length: count }, (_, i) => {
      const t = i / (count - 1);
      const v = start.map((a, j) => Math.round((a + t * (end[j] - a)) * 10) / 10);
      const opacity = (layer ? .23 : .53) * (.24 + .76 * Math.sin(Math.PI * t));
      return `<path opacity="${opacity.toFixed(2)}" d="M${v[0]} ${v[1]}C${v.slice(2).join(" ")}"/>`;
    }).join("");
  }).join("");
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1440 480" preserveAspectRatio="none" fill="none">
    <linearGradient id="thread">
      <stop stop-color="#ff8d33"/><stop offset=".17" stop-color="#ff5800"/>
      <stop offset=".38" stop-color="#ffa452" stop-opacity=".2"/>
      <stop offset=".62" stop-color="#ffa452" stop-opacity=".2"/>
      <stop offset=".83" stop-color="#ff6000"/><stop offset="1" stop-color="#ff8d33"/>
    </linearGradient>
    <g stroke="url(#thread)" stroke-width=".82">${paths}</g>
  </svg>`;
}
