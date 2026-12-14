// kit3d.js: a kit piece's 3D view (kit3d.go). site.js loads it on the first
// press of 3D and calls kit3d(box, model, print): it draws the .glb model in
// a canvas over the photo, wearing the print file on its design parts
// (materials named like "Design", or else the biggest part); the zipper and
// trims keep the model's own colours. Drag turns it; arrow keys too. A
// Weight slider under it widens the torso (girth) and pushes the belly out
// as the weight goes up, in the vertex shader. It draws only when
// something changes. No libraries: plain WebGL 1.
(function () {
  'use strict';

  // The body under the kit: girth widens the torso around its upright
  // middle (less at the shoulders), belly pushes the front out around the
  // waist. glTF models stand on +Y and face +Z.
  // GLSL ES 1.0 reserves words like half and fixed, and pow() of a negative
  // number is undefined, so the names and squares below avoid both.
  var VS = [
    'attribute vec3 p; attribute vec3 n; attribute vec2 uv;',
    'uniform mat4 mvp; uniform mat3 nm;',
    'uniform vec3 mid; uniform vec3 ext; uniform float girth; uniform float belly;',
    'varying vec3 vn; varying vec2 vuv;',
    'void main(){',
    '  vec3 q = p - mid;',
    '  float h = q.y / ext.y;',
    '  q.xz *= 1.0 + girth * mix(1.0, 0.3, smoothstep(0.25, 0.95, h));',
    '  float w = (h + 0.2) / 0.45;',
    '  float waist = exp(-w * w);',
    '  float front = smoothstep(-0.15, 0.6, q.z / ext.z);',
    '  float c = q.x / (ext.x * 0.42);',
    '  float centre = exp(-c * c);',
    '  q.z += belly * ext.z * waist * front * centre;',
    '  vn = nm * n; vuv = uv; gl_Position = mvp * vec4(mid + q, 1.0);',
    '}'
  ].join('\n');

  // Weight on the slider, in pounds: at REST the model is as the maker drew it.
  var LIGHT = 110, REST = 170, HEAVY = 300;
  function shape(lb) {
    var up = Math.max(0, lb - REST) / (HEAVY - REST), down = Math.max(0, REST - lb) / (REST - LIGHT);
    return { girth: up * 0.38 - down * 0.1, belly: up * 0.55 };
  }
  // Lights sit with the viewer, so the side facing you is always lit.
  var FS = [
    'precision mediump float;',
    'varying vec3 vn; varying vec2 vuv;',
    'uniform sampler2D tex; uniform vec4 col; uniform float useTex;',
    'void main(){',
    '  vec3 N = normalize(vn); if (!gl_FrontFacing) N = -N;',
    '  vec3 base = useTex > 0.5 ? texture2D(tex, vuv).rgb : col.rgb;',
    '  vec3 key = normalize(vec3(0.35, 0.55, 1.0)), fill = normalize(vec3(-0.7, 0.1, 0.4));',
    '  float d = 0.38 + 0.62 * max(dot(N, key), 0.0) + 0.18 * max(dot(N, fill), 0.0);',
    '  float s = pow(max(dot(N, normalize(key + vec3(0.0, 0.0, 1.0))), 0.0), 32.0) * col.a;',
    '  vec3 c = base * min(d, 1.08) + s;',
    '  if (!gl_FrontFacing) c *= 0.72;',
    '  gl_FragColor = vec4(c, 1.0);',
    '}'
  ].join('\n');

  // ---- 4×4 matrices, column-major like WebGL ----
  function mul(a, b) {
    var o = new Float32Array(16);
    for (var c = 0; c < 4; c++) for (var r = 0; r < 4; r++) {
      var s = 0;
      for (var k = 0; k < 4; k++) s += a[k * 4 + r] * b[c * 4 + k];
      o[c * 4 + r] = s;
    }
    return o;
  }
  function ident() { return new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]) }
  function move(x, y, z) { var m = ident(); m[12] = x; m[13] = y; m[14] = z; return m }
  function turnY(a) { var c = Math.cos(a), s = Math.sin(a), m = ident(); m[0] = c; m[2] = -s; m[8] = s; m[10] = c; return m }
  function turnX(a) { var c = Math.cos(a), s = Math.sin(a), m = ident(); m[5] = c; m[6] = s; m[9] = -s; m[10] = c; return m }
  function lens(fov, aspect, near, far) {
    var f = 1 / Math.tan(fov / 2), m = new Float32Array(16);
    m[0] = f / aspect; m[5] = f; m[10] = (far + near) / (near - far); m[11] = -1; m[14] = 2 * far * near / (near - far);
    return m;
  }
  // A glTF node's own matrix: matrix, or translation × rotation × scale.
  function nodeMatrix(nd) {
    if (nd.matrix) return new Float32Array(nd.matrix);
    var t = nd.translation || [0, 0, 0], q = nd.rotation || [0, 0, 0, 1], s = nd.scale || [1, 1, 1];
    var x = q[0], y = q[1], z = q[2], w = q[3];
    return new Float32Array([
      (1 - 2 * (y * y + z * z)) * s[0], 2 * (x * y + z * w) * s[0], 2 * (x * z - y * w) * s[0], 0,
      2 * (x * y - z * w) * s[1], (1 - 2 * (x * x + z * z)) * s[1], 2 * (y * z + x * w) * s[1], 0,
      2 * (x * z + y * w) * s[2], 2 * (y * z - x * w) * s[2], (1 - 2 * (x * x + y * y)) * s[2], 0,
      t[0], t[1], t[2], 1]);
  }

  // ---- Reading the .glb ----
  var SIZE = { SCALAR: 1, VEC2: 2, VEC3: 3, VEC4: 4 };
  var KIND = { 5121: Uint8Array, 5123: Uint16Array, 5125: Uint32Array, 5126: Float32Array };

  function parse(buf) {
    var dv = new DataView(buf);
    if (dv.getUint32(0, true) !== 0x46546C67) throw new Error('not a .glb');
    var jlen = dv.getUint32(12, true);
    var gl = JSON.parse(new TextDecoder().decode(new Uint8Array(buf, 20, jlen)));
    var binAt = 20 + jlen + 8;
    function read(i) {
      var a = gl.accessors[i], bv = gl.bufferViews[a.bufferView], T = KIND[a.componentType], n = SIZE[a.type];
      var at = binAt + (bv.byteOffset || 0) + (a.byteOffset || 0), stride = bv.byteStride || 0;
      if (!stride || stride === n * T.BYTES_PER_ELEMENT) return new T(buf.slice(at, at + a.count * n * T.BYTES_PER_ELEMENT));
      // Interleaved: pick each value out with the DataView.
      var out = new T(a.count * n), size = T.BYTES_PER_ELEMENT;
      var get = { 5121: 'getUint8', 5123: 'getUint16', 5125: 'getUint32', 5126: 'getFloat32' }[a.componentType];
      for (var j = 0; j < a.count; j++) for (var k = 0; k < n; k++) out[j * n + k] = dv[get](at + j * stride + k * size, true);
      return out;
    }
    var parts = [], mats = gl.materials || [];
    function walk(ni, parent) {
      var nd = gl.nodes[ni], m = mul(parent, nodeMatrix(nd));
      if (nd.mesh != null) gl.meshes[nd.mesh].primitives.forEach(function (pr) {
        if (pr.mode != null && pr.mode !== 4) return; // triangles only
        var at = pr.attributes, p = read(at.POSITION), nrm = at.NORMAL != null ? read(at.NORMAL) : null;
        var uv = at.TEXCOORD_0 != null ? read(at.TEXCOORD_0) : new Float32Array(p.length / 3 * 2);
        for (var v = 0; v < p.length; v += 3) {
          var x = p[v], y = p[v + 1], z = p[v + 2];
          p[v] = m[0] * x + m[4] * y + m[8] * z + m[12];
          p[v + 1] = m[1] * x + m[5] * y + m[9] * z + m[13];
          p[v + 2] = m[2] * x + m[6] * y + m[10] * z + m[14];
          if (nrm) {
            x = nrm[v]; y = nrm[v + 1]; z = nrm[v + 2];
            var a = m[0] * x + m[4] * y + m[8] * z, b = m[1] * x + m[5] * y + m[9] * z, c = m[2] * x + m[6] * y + m[10] * z;
            var l = Math.sqrt(a * a + b * b + c * c) || 1;
            nrm[v] = a / l; nrm[v + 1] = b / l; nrm[v + 2] = c / l;
          }
        }
        var idx = pr.indices != null ? read(pr.indices) : null;
        if (!idx) { idx = new Uint32Array(p.length / 3); for (var q = 0; q < idx.length; q++) idx[q] = q }
        if (idx instanceof Uint8Array) idx = new Uint16Array(idx);
        parts.push({ p: p, n: nrm || flatNormals(p, idx), uv: uv, idx: idx, mat: pr.material != null ? mats[pr.material] : null, mi: pr.material });
      });
      (nd.children || []).forEach(function (c) { walk(c, m) });
    }
    var scene = gl.scenes ? gl.scenes[gl.scene || 0] : { nodes: gl.nodes.map(function (_, i) { return i }) };
    scene.nodes.forEach(function (ni) { walk(ni, ident()) });
    // The print goes on parts whose material says Design, or else the biggest.
    var design = parts.filter(function (pt) { return pt.mat && /design/i.test(pt.mat.name || '') });
    if (!design.length && parts.length) {
      var big = parts.reduce(function (a, b) { return b.p.length > a.p.length ? b : a });
      design = parts.filter(function (pt) { return pt.mi === big.mi });
    }
    design.forEach(function (pt) { pt.design = true });
    return parts;
  }

  // Normals for a part without them: each face's, shared by its corners.
  function flatNormals(p, idx) {
    var n = new Float32Array(p.length);
    for (var i = 0; i < idx.length; i += 3) {
      var a = idx[i] * 3, b = idx[i + 1] * 3, c = idx[i + 2] * 3;
      var ux = p[b] - p[a], uy = p[b + 1] - p[a + 1], uz = p[b + 2] - p[a + 2];
      var vx = p[c] - p[a], vy = p[c + 1] - p[a + 1], vz = p[c + 2] - p[a + 2];
      var x = uy * vz - uz * vy, y = uz * vx - ux * vz, z = ux * vy - uy * vx;
      [a, b, c].forEach(function (k) { n[k] += x; n[k + 1] += y; n[k + 2] += z });
    }
    for (var j = 0; j < n.length; j += 3) {
      var l = Math.hypot(n[j], n[j + 1], n[j + 2]) || 1;
      n[j] /= l; n[j + 1] /= l; n[j + 2] /= l;
    }
    return n;
  }

  // A material's colour as the screen shows it (glTF colours are linear).
  function colour(mat) {
    var f = (mat && mat.pbrMetallicRoughness && mat.pbrMetallicRoughness.baseColorFactor) || [0.03, 0.03, 0.03, 1];
    var shine = mat && mat.pbrMetallicRoughness && mat.pbrMetallicRoughness.metallicFactor > 0.5 ? 0.35 : 0.06;
    return [Math.pow(f[0], 1 / 2.2), Math.pow(f[1], 1 / 2.2), Math.pow(f[2], 1 / 2.2), shine];
  }

  // ---- The view ----
  window.kit3d = function (box, modelURL, printURL) {
    var canvas = document.createElement('canvas');
    canvas.className = 'kit-gl';
    canvas.tabIndex = 0;
    canvas.setAttribute('role', 'img');
    canvas.setAttribute('aria-label', '3D view. Drag or use the arrow keys to turn it');
    var gl = canvas.getContext('webgl', { antialias: true, alpha: true, premultipliedAlpha: true });
    if (!gl) return Promise.reject(new Error('no WebGL'));
    var big32 = gl.getExtension('OES_element_index_uint');
    var aniso = gl.getExtension('EXT_texture_filter_anisotropic') || gl.getExtension('WEBKIT_EXT_texture_filter_anisotropic');
    box.setAttribute('aria-busy', 'true');

    function shader(type, src) {
      var s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s);
      if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s));
      return s;
    }
    var prog = gl.createProgram();
    gl.attachShader(prog, shader(gl.VERTEX_SHADER, VS));
    gl.attachShader(prog, shader(gl.FRAGMENT_SHADER, FS));
    gl.linkProgram(prog);
    gl.useProgram(prog);
    var loc = {
      p: gl.getAttribLocation(prog, 'p'), n: gl.getAttribLocation(prog, 'n'), uv: gl.getAttribLocation(prog, 'uv'),
      mvp: gl.getUniformLocation(prog, 'mvp'), nm: gl.getUniformLocation(prog, 'nm'),
      col: gl.getUniformLocation(prog, 'col'), useTex: gl.getUniformLocation(prog, 'useTex'), tex: gl.getUniformLocation(prog, 'tex'),
      mid: gl.getUniformLocation(prog, 'mid'), ext: gl.getUniformLocation(prog, 'ext'),
      girth: gl.getUniformLocation(prog, 'girth'), belly: gl.getUniformLocation(prog, 'belly')
    };

    var model = fetch(modelURL).then(function (r) { if (!r.ok) throw new Error(r.status); return r.arrayBuffer() }).then(parse);
    var picture = new Promise(function (ok, no) {
      var img = new Image(); img.onload = function () { ok(img) }; img.onerror = no; img.src = printURL;
    });

    return Promise.all([model, picture]).then(function (got) {
      var parts = got[0], img = got[1];
      // Make the print a power-of-two square, so it can have mipmaps (sharp and smooth at any distance).
      var side = Math.min(gl.getParameter(gl.MAX_TEXTURE_SIZE), 2048), src = img;
      if (img.naturalWidth !== side || img.naturalHeight !== side) {
        src = document.createElement('canvas'); src.width = src.height = side;
        src.getContext('2d').drawImage(img, 0, 0, side, side);
      }
      var tex = gl.createTexture();
      gl.bindTexture(gl.TEXTURE_2D, tex);
      gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false); // glTF's texture corner (0,0) is the picture's top left
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGB, gl.RGB, gl.UNSIGNED_BYTE, src);
      gl.generateMipmap(gl.TEXTURE_2D);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
      if (aniso) gl.texParameterf(gl.TEXTURE_2D, aniso.TEXTURE_MAX_ANISOTROPY_EXT, Math.min(8, gl.getParameter(aniso.MAX_TEXTURE_MAX_ANISOTROPY_EXT)));

      // Buffers, and the box around everything to frame it.
      var lo = [Infinity, Infinity, Infinity], hi = [-Infinity, -Infinity, -Infinity];
      var draws = parts.filter(function (pt) { return big32 || !(pt.idx instanceof Uint32Array) }).map(function (pt) {
        for (var v = 0; v < pt.p.length; v += 3) for (var k = 0; k < 3; k++) {
          lo[k] = Math.min(lo[k], pt.p[v + k]); hi[k] = Math.max(hi[k], pt.p[v + k]);
        }
        function buf(target, data) { var b = gl.createBuffer(); gl.bindBuffer(target, b); gl.bufferData(target, data, gl.STATIC_DRAW); return b }
        return {
          p: buf(gl.ARRAY_BUFFER, pt.p), n: buf(gl.ARRAY_BUFFER, pt.n), uv: buf(gl.ARRAY_BUFFER, pt.uv),
          idx: buf(gl.ELEMENT_ARRAY_BUFFER, pt.idx), count: pt.idx.length,
          type: pt.idx instanceof Uint32Array ? gl.UNSIGNED_INT : gl.UNSIGNED_SHORT,
          design: pt.design, col: pt.design ? [1, 1, 1, 0.05] : colour(pt.mat)
        };
      });
      var mid = [(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2];
      var radius = Math.hypot(hi[0] - lo[0], hi[1] - lo[1], hi[2] - lo[2]) / 2 || 1;
      var fov = 30 * Math.PI / 180, dist = radius / Math.sin(fov / 2) * 0.92;

      // ext: half the model's size each way
      var ext = [Math.max((hi[0] - lo[0]) / 2, 1e-6), Math.max((hi[1] - lo[1]) / 2, 1e-6), Math.max((hi[2] - lo[2]) / 2, 1e-6)];
      var yaw = 0, pitch = 0, queued = false, body = shape(REST);
      gl.enable(gl.DEPTH_TEST);
      gl.clearColor(0, 0, 0, 0);
      gl.uniform1i(loc.tex, 0);

      function draw() {
        queued = false;
        gl.viewport(0, 0, canvas.width, canvas.height);
        gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
        var turn = mul(turnX(pitch), turnY(yaw));
        var far = dist * (1 + Math.max(body.girth, 0) * 0.9); // step back as it grows, so it still fits
        var mv = mul(move(0, 0, -far), mul(turn, move(-mid[0], -mid[1], -mid[2])));
        gl.uniformMatrix4fv(loc.mvp, false, mul(lens(fov, canvas.width / canvas.height || 1, far / 10, far * 3), mv));
        gl.uniform3fv(loc.mid, mid);
        gl.uniform3fv(loc.ext, ext);
        gl.uniform1f(loc.girth, body.girth);
        gl.uniform1f(loc.belly, body.belly);
        gl.uniformMatrix3fv(loc.nm, false, new Float32Array([turn[0], turn[1], turn[2], turn[4], turn[5], turn[6], turn[8], turn[9], turn[10]]));
        draws.forEach(function (d) {
          [['p', 3], ['n', 3], ['uv', 2]].forEach(function (a) {
            if (loc[a[0]] < 0) return;
            gl.bindBuffer(gl.ARRAY_BUFFER, d[a[0]]);
            gl.enableVertexAttribArray(loc[a[0]]);
            gl.vertexAttribPointer(loc[a[0]], a[1], gl.FLOAT, false, 0, 0);
          });
          gl.uniform4fv(loc.col, d.col);
          gl.uniform1f(loc.useTex, d.design ? 1 : 0);
          gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, d.idx);
          gl.drawElements(gl.TRIANGLES, d.count, d.type, 0);
        });
      }
      function redraw() { if (!queued) { queued = true; requestAnimationFrame(draw) } }
      function fit() {
        var dpr = Math.min(window.devicePixelRatio || 1, 2), w = Math.round(canvas.clientWidth * dpr), h = Math.round(canvas.clientHeight * dpr);
        if (w && h && (w !== canvas.width || h !== canvas.height)) { canvas.width = w; canvas.height = h; redraw() }
      }
      function turnBy(dx, dy) {
        yaw += dx; pitch = Math.max(-0.7, Math.min(0.7, pitch + dy)); redraw();
      }

      // Drag to turn. Up and down scroll the page on a phone (touch-action: pan-y).
      var drag = null;
      canvas.addEventListener('pointerdown', function (e) { drag = { x: e.clientX, y: e.clientY, id: e.pointerId }; canvas.setPointerCapture(e.pointerId) });
      canvas.addEventListener('pointermove', function (e) {
        if (!drag || e.pointerId !== drag.id) return;
        var k = 5 / Math.max(canvas.clientWidth, 200);
        turnBy((e.clientX - drag.x) * k, e.pointerType === 'touch' ? 0 : (e.clientY - drag.y) * k);
        drag.x = e.clientX; drag.y = e.clientY;
      });
      ['pointerup', 'pointercancel'].forEach(function (t) { canvas.addEventListener(t, function () { drag = null }) });
      canvas.addEventListener('keydown', function (e) {
        var step = { ArrowLeft: [-0.3, 0], ArrowRight: [0.3, 0], ArrowUp: [0, -0.2], ArrowDown: [0, 0.2] }[e.key];
        if (step) { e.preventDefault(); turnBy(step[0], step[1]) }
      });

      // The Weight slider: shown with the 3D view (site.css), a fresh view starts at REST.
      var wt = document.createElement('label');
      wt.className = 'kit-weight';
      wt.innerHTML = '<span>Weight</span><input type="range" min="' + LIGHT + '" max="' + HEAVY + '" step="5" value="' + REST + '"><output>' + REST + ' lb</output>';
      var range = wt.querySelector('input'), out = wt.querySelector('output');
      range.addEventListener('input', function () {
        var lb = +range.value;
        out.textContent = lb + ' lb';
        range.setAttribute('aria-valuetext', lb + ' pounds');
        body = shape(lb);
        redraw();
      });

      box.appendChild(canvas);
      box.appendChild(wt);
      if (window.ResizeObserver) new ResizeObserver(fit).observe(canvas); else window.addEventListener('resize', fit);
      fit();
      redraw();
      box.removeAttribute('aria-busy');
    }).catch(function (err) {
      box.removeAttribute('aria-busy');
      throw err;
    });
  };
})();
