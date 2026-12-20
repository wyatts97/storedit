// Draws pictures with the graphics card: the layers of a video, or of a design.
import { look, tidy, type Recipe } from "../edit/recipe.ts";
import { size, type Layer, type Project } from "./project.ts";

const vertex = `#version 300 es
in vec2 at; out vec2 spot; uniform mat3 place;
void main() { spot = at; vec2 p = (place * vec3(at, 1)).xy; gl_Position = vec4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0, 1); }`;
// Light and colour as in edit/paint.ts and internal/edit. Masks and shapes are
// measured in pixels of the frame, from the edge of the box inwards.
const fragment = `#version 300 es
precision highp float;
uniform sampler2D photo, table; uniform float colour, alpha; uniform bool plain, solid, masked;
uniform vec4 part, fill, line; uniform vec2 box, fadeDir; uniform int shape; uniform float corner, soft, fadeLen, lineWidth;
in vec2 spot; out vec4 result;
float bend(float v, int c) {
  float x = v * 255.0; int i = int(min(x, 254.0));
  return mix(texelFetch(table, ivec2(i, 0), 0)[c], texelFetch(table, ivec2(i + 1, 0), 0)[c], x - float(i));
}
void main() {
  vec2 half_ = box * 0.5, q = spot * box - half_;
  float edge;
  if (shape == 2) { vec2 n = q / half_; float k = length(n); edge = (1.0 - k) * k / max(length(n / half_), 1e-6); }
  else if (shape == 1) { float r = min(corner, min(half_.x, half_.y)); vec2 d = abs(q) - (half_ - r); edge = r - length(max(d, 0.0)) - min(max(d.x, d.y), 0.0); }
  else edge = min(half_.x - abs(q.x), half_.y - abs(q.y));
  float aa = max(fwidth(edge), 1e-4);
  vec4 v;
  if (solid) v = mix(line, fill, clamp((edge - lineWidth) / aa + 0.5, 0.0, 1.0));
  else {
    v = texture(photo, part.xy + spot * part.zw); // its colours are already multiplied by how solid it is
    if (!plain && v.a > 0.0) {
      vec3 c = v.rgb / v.a;
      c = vec3(bend(c.r, 0), bend(c.g, 1), bend(c.b, 2));
      v.rgb = clamp(mix(vec3(dot(c, vec3(0.2126, 0.7152, 0.0722))), c, colour), 0.0, 1.0) * v.a;
    }
  }
  float m = 1.0;
  if (masked) {
    m = soft > 0.0 ? clamp(edge / soft, 0.0, 1.0) : clamp(edge / aa + 0.5, 0.0, 1.0);
    if (fadeLen > 0.0) {
      float t = (dot(q, fadeDir) / (abs(fadeDir.x) * half_.x + abs(fadeDir.y) * half_.y) + 1.0) * 0.5;
      m *= clamp((1.0 - t) / fadeLen, 0.0, 1.0);
    }
  }
  result = v * alpha * m;
}`;

/** A picture to draw. Stamp changes whenever the picture does. */
export interface Picture { of: TexImageSource; stamp: number | string; still: boolean }

/** How the edge of a box is cut, in pixels of the frame. */
export interface Cut {
  /** 0: the box, 1: rounded corners, 2: an ellipse. */
  shape: 0 | 1 | 2;
  corner?: number;
  /** How far in from the edge it fades. */
  soft?: number;
  /** Fades out towards a side: a direction, and the part of the box it takes. */
  fade?: { x: number; y: number; length: number };
}

/** One thing to draw: a picture, or a shape in colours, in a box placed in the frame. */
export interface Sprite {
  key: string;
  pic?: Picture;
  /** For a shape: colours as #rrggbb or #rrggbbaa, and the width of its outline. */
  fill?: string;
  line?: string;
  lineWidth?: number;
  /** Middle and size of the box in pixels of the frame, and degrees clockwise. */
  x: number;
  y: number;
  w: number;
  h: number;
  turn: number;
  alpha: number;
  look?: Recipe;
  /** The part of the picture shown: left, top, width, height, as parts of it. */
  part?: [number, number, number, number];
  cut?: Cut;
}

interface Kept { texture: WebGLTexture; stamp: number | string; used: number }
interface Table { texture: WebGLTexture; colour: number; used: number }

const colours = (hex = "", alpha = 1): number[] => {
  const m = /^#([0-9a-f]{6})([0-9a-f]{2})?$/i.exec(hex);
  if (!m) return [0, 0, 0, 0];
  const n = parseInt(m[1], 16), a = (m[2] ? parseInt(m[2], 16) / 255 : 1) * alpha;
  return [((n >> 16) / 255) * a, (((n >> 8) & 255) / 255) * a, ((n & 255) / 255) * a, a];
};

export class Stage {
  private gl: WebGL2RenderingContext;
  private at: Record<string, WebGLUniformLocation | null> = {};
  private kept = new Map<string, Kept>();
  private tables = new Map<string, Table>();
  private turn = 0;
  /** The largest picture the card takes. */
  readonly most: number;

  /** see-through keeps what nothing covers empty; keep lets the picture be read after it is drawn. */
  constructor(private canvas: HTMLCanvasElement, o: { seeThrough?: boolean; keep?: boolean } = {}) {
    const gl = canvas.getContext("webgl2", { antialias: true, alpha: !!o.seeThrough, premultipliedAlpha: true, preserveDrawingBuffer: !!o.keep, powerPreference: "high-performance" });
    if (!gl) throw new Error("This browser has WebGL switched off, which the studio needs.");
    this.gl = gl;
    this.most = gl.getParameter(gl.MAX_TEXTURE_SIZE) as number;
    const program = gl.createProgram();
    for (const [kind, text] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]] as const) {
      const s = gl.createShader(kind)!;
      gl.shaderSource(s, text);
      gl.compileShader(s);
      gl.attachShader(program, s);
    }
    gl.bindAttribLocation(program, 0, "at");
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS) && !gl.isContextLost()) throw new Error(`The picture cannot be drawn: ${gl.getProgramInfoLog(program)}`);
    gl.useProgram(program);
    for (const n of ["place", "colour", "alpha", "plain", "table", "solid", "masked", "part", "fill", "line", "box", "fadeDir", "shape", "corner", "soft", "fadeLen", "lineWidth"]) this.at[n] = gl.getUniformLocation(program, n);
    gl.uniform1i(this.at.table, 1);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([0, 0, 1, 0, 0, 1, 1, 1]), gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0);
    gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
  }

  /** The layers of a video at one frame. */
  draw(p: Project, layers: Layer[], picture: (l: Layer) => Picture | null, width: number, height: number) {
    const l: Sprite[] = [];
    for (const x of layers) {
      const pic = picture(x);
      if (!pic) continue;
      const c = x.clip, [w, h] = size(p, c);
      l.push({ key: c.id, pic, x: ((c.x ?? 0.5) + x.aside) * p.w, y: (c.y ?? 0.5) * p.h, w, h, turn: c.turn ?? 0, alpha: x.alpha, look: c.look });
    }
    this.paint(p.w, p.h, l, width, height);
  }

  /** Sprites, the lowest first, on a frame of fw by fh drawn at width by height. A background of "" is empty. */
  paint(fw: number, fh: number, sprites: Sprite[], width: number, height: number, background = "#000000") {
    const { gl, canvas } = this;
    if (canvas.width !== width || canvas.height !== height) { canvas.width = width; canvas.height = height; }
    gl.viewport(0, 0, width, height);
    this.turn++;
    gl.clearColor(...(colours(background) as [number, number, number, number]));
    gl.clear(gl.COLOR_BUFFER_BIT);
    for (const s of sprites) {
      if (s.alpha <= 0 || s.w <= 0 || s.h <= 0) continue;
      const solid = !s.pic;
      if (!solid && !this.load(s.key, s.pic!)) continue;
      const { w, h } = s, a = (s.turn * Math.PI) / 180, cos = Math.cos(a), sin = Math.sin(a);
      // From the box, 0 to 1, to the frame, 0 to 1.
      gl.uniformMatrix3fv(this.at.place, true, [
        (cos * w) / fw, (-sin * h) / fw, (s.x - (cos * w - sin * h) / 2) / fw,
        (sin * w) / fh, (cos * h) / fh, (s.y - (sin * w + cos * h) / 2) / fh, 0, 0, 1]);
      gl.uniform1f(this.at.alpha, s.alpha);
      gl.uniform1i(this.at.solid, Number(solid));
      gl.uniform4fv(this.at.part, s.part ?? [0, 0, 1, 1]);
      gl.uniform2f(this.at.box, w, h);
      const c = s.cut, masked = !!c && (c.shape > 0 || !!c.soft || !!c.fade?.length);
      gl.uniform1i(this.at.masked, Number(masked));
      gl.uniform1i(this.at.shape, c?.shape ?? 0);
      gl.uniform1f(this.at.corner, c?.corner ?? 0);
      gl.uniform1f(this.at.soft, c?.soft ?? 0);
      const f = c?.fade, n = f ? Math.hypot(f.x, f.y) || 1 : 1;
      gl.uniform2f(this.at.fadeDir, f ? f.x / n : 1, f ? f.y / n : 0);
      gl.uniform1f(this.at.fadeLen, f?.length ?? 0);
      if (solid) {
        gl.uniform4fv(this.at.fill, colours(s.fill));
        gl.uniform4fv(this.at.line, colours(s.line));
        gl.uniform1f(this.at.lineWidth, s.line ? s.lineWidth ?? 0 : 0);
        gl.uniform1i(this.at.plain, 1);
      } else this.colour(s.look);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    }
    for (const m of [this.kept, this.tables]) for (const [k, v] of m) if (this.turn - v.used > 120) { gl.deleteTexture(v.texture); m.delete(k); }
  }

  private load(key: string, pic: Picture): boolean {
    const { gl } = this;
    let t = this.kept.get(key);
    gl.activeTexture(gl.TEXTURE0);
    if (!t) {
      t = { texture: gl.createTexture(), stamp: "", used: 0 };
      this.kept.set(key, t);
      gl.bindTexture(gl.TEXTURE_2D, t.texture);
      for (const side of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) gl.texParameteri(gl.TEXTURE_2D, side, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, pic.still ? gl.LINEAR_MIPMAP_LINEAR : gl.LINEAR);
    } else gl.bindTexture(gl.TEXTURE_2D, t.texture);
    t.used = this.turn;
    if (t.stamp !== pic.stamp) {
      try { gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, pic.of); } catch { return t.stamp !== ""; }
      if (pic.still) gl.generateMipmap(gl.TEXTURE_2D);
      t.stamp = pic.stamp;
    }
    return true;
  }

  private colour(r: Recipe | undefined) {
    const { gl } = this, key = r ? JSON.stringify(tidy(r)) : "{}";
    gl.uniform1i(this.at.plain, Number(key === "{}"));
    if (key === "{}") return;
    gl.activeTexture(gl.TEXTURE1);
    let t = this.tables.get(key);
    if (!t) {
      const l = look(r!);
      t = { texture: gl.createTexture(), colour: l.colour, used: 0 };
      this.tables.set(key, t);
      gl.bindTexture(gl.TEXTURE_2D, t.texture);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
      gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, 256, 1, 0, gl.RGBA, gl.FLOAT, l.table);
      gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
    } else gl.bindTexture(gl.TEXTURE_2D, t.texture);
    t.used = this.turn;
    gl.uniform1f(this.at.colour, t.colour);
  }

  close() { this.gl.getExtension("WEBGL_lose_context")?.loseContext(); }
}
