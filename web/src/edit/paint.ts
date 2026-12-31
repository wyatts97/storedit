import { apply, back, look, LOOK, place, type Box, type Recipe } from "./recipe.ts";

/** Draws an edited photo, or a moment of a video. */
export interface Painter {
  /** Takes another picture of the same size, such as the next one of a video that plays. */
  load(picture: Picture, still?: boolean): void;
  /** view is the part of the turned picture to show; width and height are in real pixels. */
  draw(r: Recipe, view: Box | undefined, width: number, height: number, plain: boolean): void;
  close(): void;
}
type Picture = TexImageSource & CanvasImageSource;

/** With the graphics card where the browser lets it, and otherwise without. w and h are the size of the picture, upright. */
export function painter(canvas: HTMLCanvasElement, first: Picture, w: number, h: number): Painter {
  const gl = canvas.getContext("webgl2", { antialias: false });
  return gl ? new Paint(canvas, gl, first, w, h) : new Slow(canvas, first, w, h);
}

const vertex = `#version 300 es
in vec2 at; out vec2 spot;
void main() { spot = vec2(at.x, 1.0 - at.y); gl_Position = vec4(at * 2.0 - 1.0, 0, 1); }`;
// The same steps as look.apply in internal/edit: a table for each channel, then colourfulness.
const fragment = `#version 300 es
precision highp float;
uniform sampler2D photo, table; uniform mat3 from; uniform float colour; uniform bool plain;
in vec2 spot; out vec4 result;
float bend(float v, int c) {
  float x = v * 255.0; int i = int(min(x, 254.0));
  return mix(texelFetch(table, ivec2(i, 0), 0)[c], texelFetch(table, ivec2(i + 1, 0), 0)[c], x - float(i));
}
void main() {
  vec2 p = (from * vec3(spot, 1)).xy;
  if (p.x < 0.0 || p.y < 0.0 || p.x > 1.0 || p.y > 1.0) { result = vec4(0); return; }
  vec4 v = texture(photo, p);
  if (!plain) {
    vec3 c = vec3(bend(v.r, 0), bend(v.g, 1), bend(v.b, 2));
    v.rgb = clamp(mix(vec3(dot(c, vec3(0.2126, 0.7152, 0.0722))), c, colour), 0.0, 1.0);
  }
  result = vec4(v.rgb * v.a, v.a);
}`;

/** Without a graphics card. Enough for a photo, and slower with light and colour on a large screen. */
class Slow implements Painter {
  private pen: CanvasRenderingContext2D;
  private picture!: CanvasImageSource;
  constructor(private canvas: HTMLCanvasElement, first: Picture, private w: number, private h: number) {
    const pen = canvas.getContext("2d", { willReadFrequently: true });
    if (!pen) throw new Error("This browser could not draw the picture.");
    this.pen = pen;
    this.load(first);
  }

  load(picture: Picture) {
    this.picture = picture;
    if (!(picture instanceof HTMLCanvasElement)) return;
    const c = document.createElement("canvas"); // whoever made that one empties it
    c.width = picture.width;
    c.height = picture.height;
    c.getContext("2d")!.drawImage(picture, 0, 0);
    this.picture = c;
  }

  draw(r: Recipe, view: Box | undefined, width: number, height: number, plain: boolean) {
    const { canvas, pen, w, h } = this;
    canvas.width = width; // this empties it too
    canvas.height = height;
    pen.imageSmoothingQuality = "high";
    pen.setTransform(...place(r, w, h, view ?? r.crop ?? [0, 0, 1, 1], width, height));
    pen.drawImage(this.picture, 0, 0, w, h);
    if (plain || !width || !height || !LOOK.some((k) => r[k])) return;
    const p = pen.getImageData(0, 0, width, height);
    apply(look(r), p.data);
    pen.putImageData(p, 0, 0);
  }

  close() { this.canvas.width = 0; }
}

/** With the graphics card, fast enough to follow a slider. */
class Paint implements Painter {
  private set: (name: string) => WebGLUniformLocation | null;
  private of = "";
  constructor(private canvas: HTMLCanvasElement, private gl: WebGL2RenderingContext, first: Picture, private w: number, private h: number) {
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
    this.set = (name) => gl.getUniformLocation(program, name);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([0, 0, 1, 0, 0, 1, 1, 1]), gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0);
    gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);

    gl.bindTexture(gl.TEXTURE_2D, gl.createTexture());
    this.load(first);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.activeTexture(gl.TEXTURE1);
    gl.bindTexture(gl.TEXTURE_2D, gl.createTexture());
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    gl.uniform1i(this.set("table"), 1);
  }

  load(picture: Picture, still = true) {
    const { gl } = this;
    gl.activeTexture(gl.TEXTURE0);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, picture);
    if (still) gl.generateMipmap(gl.TEXTURE_2D); // smooth when shown smaller
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, still ? gl.LINEAR_MIPMAP_LINEAR : gl.LINEAR);
  }

  draw(r: Recipe, view: Box | undefined, width: number, height: number, plain: boolean) {
    const { gl, canvas } = this;
    if (canvas.width !== width || canvas.height !== height) { canvas.width = width; canvas.height = height; gl.viewport(0, 0, width, height); }
    const m = back(r, this.w, this.h, view);
    gl.uniformMatrix3fv(this.set("from"), true, [...m, 0, 0, 1]);
    gl.uniform1i(this.set("plain"), Number(plain));
    const l = look(r), now = l.table.join();
    if (now !== this.of) {
      gl.activeTexture(gl.TEXTURE1);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, 256, 1, 0, gl.RGBA, gl.FLOAT, l.table);
      this.of = now;
    }
    gl.uniform1f(this.set("colour"), l.colour);
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
  }

  /** Browsers allow only a few of these at a time, so it is handed back at once. */
  close() { this.gl.getExtension("WEBGL_lose_context")?.loseContext(); }
}
