import { GoogleGenAI, InteractionWebRTCTransport } from "@google/genai";

// DOM references
const els = {
  remoteAudio: document.getElementById("remote-audio"),
  localVideo: document.getElementById("local-video"),
  avatarCanvas: document.getElementById("avatar-canvas"),
  speakingHalo: document.getElementById("speaking-halo"),
  webcamPip: document.getElementById("webcam-pip"),
  pipOff: document.getElementById("pip-off-overlay"),
  pipBadge: document.getElementById("pip-badge"),
  captionsStack: document.getElementById("captions-stack"),
  voiceBars: document.getElementById("voice-bars"),
  toolToast: document.getElementById("tool-toast"),
  errorBanner: document.getElementById("error-banner"),
  activeName: document.getElementById("active-name"),
  statusBadge: document.getElementById("status-badge"),
  statusText: document.getElementById("status-text"),

  btnPin: document.getElementById("btn-pin"),
  btnMini: document.getElementById("btn-mode-mini"),
  btnFloating: document.getElementById("btn-mode-floating"),
  btnStudio: document.getElementById("btn-mode-studio"),
  btnHideTray: document.getElementById("btn-hide-tray"),

  btnLive: document.getElementById("btn-live"),
  btnLiveLabel: document.getElementById("btn-live-label"),
  btnMic: document.getElementById("btn-mic"),
  btnCam: document.getElementById("btn-cam"),
  btnScreen: document.getElementById("btn-screen"),

  chatForm: document.getElementById("chat-form"),
  chatInput: document.getElementById("chat-input"),

  advisorGrid: document.getElementById("advisor-grid"),
  avatarUpload: document.getElementById("avatar-upload"),
  selectVoice: document.getElementById("select-voice"),
  selectLang: document.getElementById("select-lang"),
  toggleTopMost: document.getElementById("toggle-topmost"),
  toggleAutoConnect: document.getElementById("toggle-autoconnect"),
  toggleAutoStart: document.getElementById("toggle-autostart"),
  customPrompt: document.getElementById("custom-prompt"),
  keyStatusText: document.getElementById("key-status-text"),
  btnChangeKey: document.getElementById("btn-change-key"),
  btnSaveSettings: document.getElementById("btn-save-settings"),

  setupModal: document.getElementById("setup-modal"),
  setupKeyInput: document.getElementById("setup-api-key"),
  setupError: document.getElementById("setup-error"),
  btnGetKey: document.getElementById("btn-get-key"),
  btnSaveKey: document.getElementById("btn-save-key"),
};

// App state
const state = {
  config: null,
  advisors: [],
  hasApiKey: false,
  maskedKey: "",
  isLive: false,
  isConnecting: false,
  micEnabled: true,
  camEnabled: true,
  mediaStream: null,
  session: null,
  transport: null,
  interactionId: null,
  authToken: null,
  shouldStayLive: false,

  // Real-photo avatar animation state
  avatarImg: new Image(),
  avatarLoaded: false,
  audioCtx: null,
  analyser: null,
  analyserBuf: null,
  voiceEnergy: 0,
  smoothEnergy: 0,
  blinkState: 0,
  nextBlinkAt: performance.now() + 2600,
  captions: new Map(), // transcript_id -> { source, text, updatedAt }
};

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...opts,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data;
}

function showError(msg) {
  if (!msg) {
    els.errorBanner.classList.add("hidden");
    els.errorBanner.textContent = "";
    return;
  }
  els.errorBanner.textContent = msg;
  els.errorBanner.classList.remove("hidden");
}

let toastTimer = null;
function showToolToast(msg) {
  els.toolToast.textContent = msg;
  els.toolToast.classList.remove("hidden");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => els.toolToast.classList.add("hidden"), 3200);
}

function setStatus(kind, text) {
  els.statusBadge.className = `status-pill status-${kind}`;
  els.statusText.textContent = text;
  els.speakingHalo.classList.toggle("is-speaking", kind === "speaking");
  els.speakingHalo.classList.toggle("is-listening", kind === "live");
}

function syncModeUI(mode) {
  document.body.dataset.mode = mode;
  els.btnMini.classList.toggle("active", mode === "mini");
  els.btnFloating.classList.toggle("active", mode === "floating");
  els.btnStudio.classList.toggle("active", mode === "studio");
  resizeCanvas();
}
window.__lavistoSyncMode = syncModeUI;

function updateMediaButtons() {
  els.btnMic.classList.toggle("off", !state.micEnabled);
  els.btnMic.querySelector(".ico-on").classList.toggle("hidden", !state.micEnabled);
  els.btnMic.querySelector(".ico-off").classList.toggle("hidden", state.micEnabled);

  els.btnCam.classList.toggle("off", !state.camEnabled);
  els.btnCam.querySelector(".ico-on").classList.toggle("hidden", !state.camEnabled);
  els.btnCam.querySelector(".ico-off").classList.toggle("hidden", state.camEnabled);

  const hasLiveVideo = state.camEnabled && !!state.mediaStream?.getVideoTracks().some((t) => t.readyState === "live");
  els.pipOff.classList.toggle("hidden", hasLiveVideo);
  els.pipBadge.classList.toggle("hidden", !hasLiveVideo);
  els.pipBadge.textContent = "SEEING YOU";
}

function updateLiveButton() {
  els.btnLive.classList.toggle("is-live", state.isLive || state.isConnecting);
  if (state.isConnecting) {
    els.btnLiveLabel.textContent = "Connecting...";
  } else if (state.isLive) {
    els.btnLiveLabel.textContent = "End Live";
  } else {
    els.btnLiveLabel.textContent = "Go Live";
  }
}

function resolveCurrentAdvisor() {
  const cfg = state.config || {};
  if (cfg.advisorId === "custom" && cfg.hasCustomAvatar) {
    return {
      id: "custom",
      name: cfg.customName || "My Companion",
      role: "Custom Real Photo",
      avatar: `/assets/custom-avatar.jpg?t=${Date.now()}`,
    };
  }
  return state.advisors.find((a) => a.id === cfg.advisorId) || state.advisors[0] || {
    id: "maya",
    name: "Maya",
    role: "Everyday Companion",
    avatar: "/assets/maya.jpg",
  };
}

function loadAvatarPortrait() {
  const adv = resolveCurrentAdvisor();
  els.activeName.textContent = adv.name;
  const img = new Image();
  img.onload = () => {
    state.avatarImg = img;
    state.avatarLoaded = true;
  };
  img.src = adv.avatar;
}

function renderAdvisorCards() {
  const cfg = state.config || {};
  const list = [...state.advisors];
  if (cfg.hasCustomAvatar) {
    list.push({
      id: "custom",
      name: cfg.customName || "My Companion",
      role: "Your Uploaded Photo",
      avatar: `/assets/custom-avatar.jpg?t=${Date.now()}`,
      voice: cfg.voice,
    });
  }
  els.advisorGrid.innerHTML = "";
  for (const adv of list) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = `advisor-card ${cfg.advisorId === adv.id ? "selected" : ""}`;
    btn.innerHTML = `
      <img src="${adv.avatar}" alt="${adv.name}" class="advisor-thumb" />
      <div class="advisor-info">
        <strong>${adv.name}</strong>
        <small>${adv.role}</small>
      </div>
    `;
    btn.addEventListener("click", () => {
      state.config.advisorId = adv.id;
      if (adv.voice && adv.id !== "custom") {
        state.config.voice = adv.voice;
        els.selectVoice.value = adv.voice;
      }
      renderAdvisorCards();
      loadAvatarPortrait();
    });
    els.advisorGrid.appendChild(btn);
  }
}

function renderCaptions() {
  const items = Array.from(state.captions.values())
    .filter((c) => c.text && c.text.trim())
    .sort((a, b) => a.updatedAt - b.updatedAt)
    .slice(-2);

  els.captionsStack.innerHTML = "";
  if (items.length === 0) {
    const hint = document.createElement("div");
    hint.className = "caption-line caption-hint";
    hint.innerHTML = state.isLive
      ? "Seeing you live — just speak naturally anytime."
      : "Tap <strong>Go Live</strong> to start real-time camera vision &amp; voice.";
    els.captionsStack.appendChild(hint);
    return;
  }

  for (const item of items) {
    const div = document.createElement("div");
    div.className = `caption-line ${item.source === "user" ? "caption-user" : "caption-model"}`;
    div.textContent = item.text.trim();
    els.captionsStack.appendChild(div);
  }
}

// =========================================================================
// Living Real-Photo Canvas Renderer (Breathing, Gaze, Blink & Voice Motion)
// =========================================================================
const ctx = els.avatarCanvas.getContext("2d");

function resizeCanvas() {
  const rect = els.avatarCanvas.parentElement.getBoundingClientRect();
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  els.avatarCanvas.width = Math.max(1, Math.floor(rect.width * dpr));
  els.avatarCanvas.height = Math.max(1, Math.floor(rect.height * dpr));
}

window.addEventListener("resize", resizeCanvas);

function sampleAudioEnergy() {
  if (!state.analyser || !state.analyserBuf) {
    state.voiceEnergy *= 0.85;
    return state.voiceEnergy;
  }
  state.analyser.getByteFrequencyData(state.analyserBuf);
  let sum = 0;
  // Focus on human speech frequencies (lower-mid bins)
  const count = Math.min(36, state.analyserBuf.length);
  for (let i = 1; i < count; i++) {
    sum += state.analyserBuf[i];
  }
  const avg = sum / (count * 255);
  state.voiceEnergy = Math.min(1, avg * 2.4);
  return state.voiceEnergy;
}

const barSpans = Array.from(els.voiceBars.querySelectorAll("span"));

function renderAvatarLoop(now) {
  requestAnimationFrame(renderAvatarLoop);
  const w = els.avatarCanvas.width;
  const h = els.avatarCanvas.height;
  if (w < 2 || h < 2) return;

  const energy = sampleAudioEnergy();
  state.smoothEnergy += (energy - state.smoothEnergy) * 0.25;
  const speaking = state.isLive && state.smoothEnergy > 0.065;

  if (state.isLive) {
    setStatus(speaking ? "speaking" : "live", speaking ? "Speaking" : "Seeing & Listening");
  }

  // Update voice visualizer bars
  els.voiceBars.classList.toggle("active", state.isLive);
  for (let i = 0; i < barSpans.length; i++) {
    const wave = Math.sin(now * 0.012 + i * 0.85) * 0.5 + 0.5;
    const bh = state.isLive ? Math.max(3, Math.round(3 + state.smoothEnergy * 11 * (0.45 + wave * 0.75))) : 3;
    barSpans[i].style.height = `${bh}px`;
  }

  // Background fill
  ctx.clearRect(0, 0, w, h);
  ctx.fillStyle = "#0e111a";
  ctx.fillRect(0, 0, w, h);

  if (!state.avatarLoaded) return;

  const img = state.avatarImg;
  const imgRatio = img.width / img.height;
  const canvasRatio = w / h;

  // Natural idle breathing & subtle conversational head movement
  const t = now * 0.001;
  const breathY = Math.sin(t * 1.35) * (h * 0.006);
  const swayX = Math.sin(t * 0.62) * (w * 0.005) + Math.sin(t * 4.4) * (w * 0.004 * state.smoothEnergy);
  const speakLift = -state.smoothEnergy * (h * 0.008);
  const zoom = 1 + Math.sin(t * 1.35) * 0.004 + state.smoothEnergy * 0.016;
  const tilt = Math.sin(t * 0.52) * 0.006 + Math.sin(t * 3.8) * 0.008 * state.smoothEnergy;

  // In wide landscape viewports (Studio mode), paint a subtle blurred atmospheric fill so the portrait keeps natural head-and-shoulders framing without cropping the forehead
  let drawW, drawH;
  if (canvasRatio > imgRatio * 1.12) {
    ctx.save();
    ctx.filter = "blur(26px) brightness(0.45)";
    const bgW = w * 1.15;
    const bgH = bgW / imgRatio;
    ctx.drawImage(img, (w - bgW) * 0.5, (h - bgH) * 0.35, bgW, bgH);
    ctx.restore();
    drawH = h * 1.05;
    drawW = drawH * imgRatio;
  } else if (canvasRatio > imgRatio) {
    drawW = w * 1.04;
    drawH = drawW / imgRatio;
  } else {
    drawH = h * 1.05;
    drawW = drawH * imgRatio;
  }

  const finalW = drawW * zoom;
  const finalH = drawH * zoom;
  const cx = w * 0.5 + swayX;
  const cy = h * 0.48 + breathY + speakLift;

  ctx.save();
  ctx.translate(cx, cy);
  ctx.rotate(tilt);
  ctx.drawImage(img, -finalW * 0.5, -finalH * 0.47, finalW, finalH);

  // Subtle lower-face expressive articulation micro-shift while speaking
  if (state.smoothEnergy > 0.05) {
    const jawShift = state.smoothEnergy * finalH * 0.0075;
    const lipTop = -finalH * 0.47 + finalH * 0.47;
    const lipH = finalH * 0.14;
    ctx.save();
    ctx.beginPath();
    ctx.ellipse(0, lipTop + lipH * 0.5, finalW * 0.16, lipH * 0.55, 0, 0, Math.PI * 2);
    ctx.clip();
    ctx.drawImage(
      img,
      0, img.height * 0.46, img.width, img.height * 0.16,
      -finalW * 0.5, lipTop + jawShift, finalW, lipH * (1 + state.smoothEnergy * 0.05)
    );
    ctx.restore();
  }
  ctx.restore();

  // Subtle periodic natural blink shimmer
  if (now >= state.nextBlinkAt) {
    state.blinkState = 1;
    state.nextBlinkAt = now + 2800 + Math.random() * 3400;
  }
  if (state.blinkState > 0) {
    state.blinkState = Math.max(0, state.blinkState - 0.14);
  }

  // Warm studio rim-glow reactive to speaking voice
  const glowAlpha = 0.08 + state.smoothEnergy * 0.26;
  const grad = ctx.createRadialGradient(w * 0.5, h * 0.38, w * 0.12, w * 0.5, h * 0.5, Math.max(w, h) * 0.72);
  grad.addColorStop(0, "rgba(0,0,0,0)");
  grad.addColorStop(0.7, `rgba(11, 13, 20, ${0.15})`);
  grad.addColorStop(1, `rgba(245, 169, 98, ${speaking ? glowAlpha : 0.04})`);
  ctx.fillStyle = grad;
  ctx.fillRect(0, 0, w, h);

  // Bottom cinematic gradient for crisp live captions legibility
  const bottomGrad = ctx.createLinearGradient(0, h * 0.58, 0, h);
  bottomGrad.addColorStop(0, "rgba(11, 13, 20, 0)");
  bottomGrad.addColorStop(1, "rgba(11, 13, 20, 0.88)");
  ctx.fillStyle = bottomGrad;
  ctx.fillRect(0, h * 0.58, w, h * 0.42);
}

// =========================================================================
// Camera / Microphone Capture & Remote Voice Analyser
// =========================================================================
async function ensureLocalMedia() {
  if (state.mediaStream) {
    const hasLiveAudio = state.mediaStream.getAudioTracks().some((t) => t.readyState === "live");
    if (hasLiveAudio) return state.mediaStream;
  }

  const videoConstraint = state.camEnabled
    ? { width: { ideal: 640 }, height: { ideal: 360 }, frameRate: { ideal: 1, max: 5 } }
    : false;

  try {
    state.mediaStream = await navigator.mediaDevices.getUserMedia({
      audio: {
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
      },
      video: videoConstraint,
    });
  } catch (err) {
    // Fallback to audio-only if PC has no webcam or camera is busy in another app
    if (videoConstraint) {
      state.camEnabled = false;
      state.mediaStream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
        video: false,
      });
      showToolToast("Camera busy or unavailable — running in Voice-Only mode");
    } else {
      throw err;
    }
  }

  els.localVideo.srcObject = state.mediaStream;
  for (const track of state.mediaStream.getAudioTracks()) {
    track.enabled = state.micEnabled;
  }
  updateMediaButtons();
  return state.mediaStream;
}

function attachRemoteAudioAnalyser(remoteStream) {
  try {
    if (!state.audioCtx) {
      state.audioCtx = new (window.AudioContext || window.webkitAudioContext)();
    }
    if (state.audioCtx.state === "suspended") {
      state.audioCtx.resume().catch(() => {});
    }
    const source = state.audioCtx.createMediaStreamSource(remoteStream);
    const analyser = state.audioCtx.createAnalyser();
    analyser.fftSize = 256;
    analyser.smoothingTimeConstant = 0.65;
    source.connect(analyser);
    state.analyser = analyser;
    state.analyserBuf = new Uint8Array(analyser.frequencyBinCount);
  } catch (e) {
    console.warn("Audio analyser fallback:", e);
  }
}

// =========================================================================
// Native Desktop Agent Function Calls from Gemini Live
// =========================================================================
async function handleFunctionCall(ev) {
  const { call_id, name, arguments: args } = ev;
  let result = {};
  let isError = false;

  try {
    if (name === "get_active_window") {
      showToolToast("Checking your active Windows app...");
      const data = await api("/api/desktop/active-window");
      result = { active_window_title: data.title || "Windows Desktop" };
    } else if (name === "capture_desktop_screen") {
      showToolToast("Looking at your Windows screen...");
      const shot = await api("/api/desktop/screenshot");
      // Send the live screen frame over WebRTC DataChannel
      if (state.session && shot.data) {
        await state.session.send({
          event_type: "input.video.append",
          data: shot.data,
          mime_type: "image/jpeg",
        });
      }
      result = { ok: true, note: "Desktop screenshot frame sent to your visual stream." };
    } else if (name === "open_url_or_app") {
      const target = args?.target || "";
      showToolToast(`Opening ${target}...`);
      await api("/api/desktop/open", {
        method: "POST",
        body: JSON.stringify({ target }),
      });
      result = { ok: true, opened: target };
    } else if (name === "copy_to_clipboard") {
      const text = args?.text || "";
      showToolToast("Copied to Windows clipboard");
      await api("/api/desktop/clipboard", {
        method: "POST",
        body: JSON.stringify({ text }),
      });
      result = { ok: true, copied_length: text.length };
    } else {
      isError = true;
      result = { error: `Unknown tool: ${name}` };
    }
  } catch (err) {
    isError = true;
    result = { error: err.message };
  }

  if (state.session) {
    await state.session.send({
      event_type: "function_result",
      call_id,
      name,
      is_error: isError,
      result: JSON.stringify(result),
    });
  }
}

// =========================================================================
// Gemini Live Interactions WebRTC Session Lifecycle
// =========================================================================
async function startLiveSession() {
  if (state.isConnecting || state.isLive) return;
  if (!state.hasApiKey) {
    els.setupModal.classList.remove("hidden");
    return;
  }

  showError("");
  state.shouldStayLive = true;
  state.isConnecting = true;
  updateLiveButton();
  setStatus("connecting", "Connecting...");

  try {
    const mediaStream = await ensureLocalMedia();
    const { interactionId, authToken } = await api("/api/live/session", { method: "POST" });
    state.interactionId = interactionId;
    state.authToken = authToken;

    await connectWebRTC(interactionId, authToken, mediaStream);
  } catch (err) {
    state.isConnecting = false;
    state.isLive = false;
    state.shouldStayLive = false;
    updateLiveButton();
    setStatus("idle", "Ready");
    showError(err.message || "Could not connect to Gemini Live.");
  }
}

async function connectWebRTC(interactionId, authToken, mediaStream) {
  const clientAi = new GoogleGenAI({ apiKey: authToken, apiVersion: "v1beta" });
  const transport = new InteractionWebRTCTransport({
    mediaStream,
    audioElement: els.remoteAudio,
    onPeerConnection: (pc) => {
      pc.addEventListener("track", (event) => {
        if (event.track.kind === "audio") {
          const stream = event.streams?.[0] || new MediaStream([event.track]);
          attachRemoteAudioAnalyser(stream);
        }
      });
    },
  });

  const session = await clientAi.interactions.connect(
    interactionId,
    { transport, api_version: "v1beta" },
    { timeout_ms: 30_000 }
  );

  state.transport = transport;
  state.session = session;
  state.isConnecting = false;
  state.isLive = true;
  transport.setAudioEnabled(state.micEnabled);
  updateLiveButton();
  setStatus("live", "Seeing & Listening");
  renderCaptions();

  // Receive loop
  (async () => {
    try {
      for await (const ev of session.receive()) {
        if (!ev || !ev.event_type) continue;

        if (ev.event_type === "output.transcript.start") {
          state.captions.set(ev.transcript_id, {
            source: ev.source || "model",
            text: ev.text || "",
            updatedAt: Date.now(),
          });
          renderCaptions();
        } else if (ev.event_type === "output.transcript.delta") {
          const cur = state.captions.get(ev.transcript_id) || {
            source: ev.source || "model",
            text: "",
            updatedAt: Date.now(),
          };
          cur.text += ev.text || "";
          cur.updatedAt = Date.now();
          state.captions.set(ev.transcript_id, cur);
          renderCaptions();
        } else if (ev.event_type === "output.transcript.stop") {
          const cur = state.captions.get(ev.transcript_id);
          if (cur) {
            if (ev.text) cur.text = ev.text;
            cur.updatedAt = Date.now();
            renderCaptions();
          }
        } else if (ev.event_type === "function_call") {
          handleFunctionCall(ev).catch((e) => console.warn("Tool error:", e));
        } else if (ev.event_type === "interaction.requires_reconnection") {
          // Seamless server-requested reconnection keeping media tracks alive
          showToolToast("Refreshing live connection...");
          try {
            await session.detach();
          } catch {}
          if (state.shouldStayLive && state.mediaStream) {
            await connectWebRTC(state.interactionId, state.authToken, state.mediaStream);
          }
          return;
        } else if (ev.event_type === "error") {
          const errMsg = ev.error?.message || ev.message || "Live session error";
          showError(errMsg);
        }
      }
    } catch (err) {
      if (state.shouldStayLive) {
        console.warn("Live receive ended:", err);
      }
    } finally {
      if (state.session === session) {
        state.isLive = false;
        state.isConnecting = false;
        state.session = null;
        state.transport = null;
        updateLiveButton();
        setStatus("idle", "Paused");
        renderCaptions();
      }
    }
  })();
}

async function stopLiveSession() {
  state.shouldStayLive = false;
  const sess = state.session;
  state.session = null;
  state.transport = null;
  state.isLive = false;
  state.isConnecting = false;
  updateLiveButton();
  setStatus("idle", "Ready");

  if (sess) {
    try {
      await sess.complete();
    } catch {
      try {
        await sess.detach();
      } catch {}
    }
  }
  renderCaptions();
}

async function toggleMic() {
  state.micEnabled = !state.micEnabled;
  if (state.transport) {
    try {
      state.transport.setAudioEnabled(state.micEnabled);
    } catch {}
  }
  if (state.mediaStream) {
    for (const t of state.mediaStream.getAudioTracks()) {
      t.enabled = state.micEnabled;
    }
  }
  updateMediaButtons();
  api("/api/config", { method: "POST", body: JSON.stringify({ micEnabled: state.micEnabled }) }).catch(() => {});
}

async function toggleCamera() {
  state.camEnabled = !state.camEnabled;
  if (state.mediaStream) {
    for (const t of state.mediaStream.getVideoTracks()) {
      t.enabled = state.camEnabled;
    }
  }
  if (state.transport) {
    try {
      state.transport.setVideoEnabled(state.camEnabled);
    } catch {}
  }
  updateMediaButtons();
  api("/api/config", { method: "POST", body: JSON.stringify({ cameraEnabled: state.camEnabled }) }).catch(() => {});
}

async function sendScreenSnapshot() {
  if (!state.isLive || !state.session) {
    showToolToast("Tap Go Live first so Lavisto can see your screen");
    return;
  }
  try {
    showToolToast("Sending desktop screenshot to Lavisto...");
    const shot = await api("/api/desktop/screenshot");
    if (shot.data) {
      await state.session.send({
        event_type: "input.video.append",
        data: shot.data,
        mime_type: "image/jpeg",
      });
      await state.session.send({
        event_type: "input",
        content: [{ type: "text", text: "I just shared my Windows desktop screen with you. Take a quick look and tell me if you see it." }],
        mode: "immediate",
      });
    }
  } catch (err) {
    showError(err.message);
  }
}

// =========================================================================
// Event Listeners & Initialization
// =========================================================================
els.btnLive.addEventListener("click", () => {
  if (state.isLive || state.isConnecting) {
    stopLiveSession();
  } else {
    startLiveSession();
  }
});

els.btnMic.addEventListener("click", toggleMic);
els.btnCam.addEventListener("click", toggleCamera);
els.webcamPip.addEventListener("click", toggleCamera);
els.btnScreen.addEventListener("click", sendScreenSnapshot);

els.chatForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const text = els.chatInput.value.trim();
  if (!text) return;
  els.chatInput.value = "";

  if (!state.isLive || !state.session) {
    await startLiveSession();
  }
  if (state.session) {
    const id = `local-${Date.now()}`;
    state.captions.set(id, { source: "user", text, updatedAt: Date.now() });
    renderCaptions();
    try {
      await state.session.send({
        event_type: "input",
        content: [{ type: "text", text }],
        mode: "immediate",
      });
    } catch (err) {
      showError(err.message);
    }
  }
});

// Window mode controls
async function setWindowMode(mode) {
  syncModeUI(mode);
  await api("/api/window/mode", { method: "POST", body: JSON.stringify({ mode }) }).catch(() => {});
}

els.btnMini.addEventListener("click", () => setWindowMode("mini"));
els.btnFloating.addEventListener("click", () => setWindowMode("floating"));
els.btnStudio.addEventListener("click", () => setWindowMode("studio"));
els.btnHideTray.addEventListener("click", () => api("/api/window/hide", { method: "POST" }).catch(() => {}));

els.btnPin.addEventListener("click", async () => {
  const next = !state.config.alwaysOnTop;
  state.config.alwaysOnTop = next;
  els.btnPin.classList.toggle("active", next);
  els.toggleTopMost.checked = next;
  await api("/api/window/topmost", { method: "POST", body: JSON.stringify({ alwaysOnTop: next }) }).catch(() => {});
});

els.toggleTopMost.addEventListener("change", async () => {
  const next = els.toggleTopMost.checked;
  state.config.alwaysOnTop = next;
  els.btnPin.classList.toggle("active", next);
  await api("/api/window/topmost", { method: "POST", body: JSON.stringify({ alwaysOnTop: next }) }).catch(() => {});
});

els.toggleAutoStart.addEventListener("change", async () => {
  const enabled = els.toggleAutoStart.checked;
  try {
    await api("/api/window/autostart", { method: "POST", body: JSON.stringify({ enabled }) });
    showToolToast(enabled ? "Will launch automatically with Windows" : "Removed from Windows startup");
  } catch (err) {
    showError(err.message);
  }
});

els.avatarUpload.addEventListener("change", () => {
  const file = els.avatarUpload.files?.[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = async () => {
    try {
      // Resize uploaded photo cleanly on an offscreen canvas to crisp 640px JPEG
      const img = new Image();
      img.onload = async () => {
        const c = document.createElement("canvas");
        const maxSide = 720;
        const scale = Math.min(1, maxSide / Math.max(img.width, img.height));
        c.width = Math.round(img.width * scale);
        c.height = Math.round(img.height * scale);
        c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
        const dataUrl = c.toDataURL("image/jpeg", 0.88);
        await api("/api/avatar/upload", {
          method: "POST",
          body: JSON.stringify({ dataUrl, name: state.config.customName || "My Companion" }),
        });
        state.config.hasCustomAvatar = true;
        state.config.advisorId = "custom";
        renderAdvisorCards();
        loadAvatarPortrait();
        showToolToast("Custom real-photo avatar saved!");
      };
      img.src = reader.result;
    } catch (err) {
      showError(err.message);
    }
  };
  reader.readAsDataURL(file);
});

els.btnSaveSettings.addEventListener("click", async () => {
  try {
    await api("/api/config", {
      method: "POST",
      body: JSON.stringify({
        advisorId: state.config.advisorId,
        voice: els.selectVoice.value,
        language: els.selectLang.value,
        alwaysOnTop: els.toggleTopMost.checked,
        autoConnect: els.toggleAutoConnect.checked,
        customPrompt: els.customPrompt.value,
      }),
    });
    showToolToast("Settings saved!");
    if (state.isLive) {
      await stopLiveSession();
      await startLiveSession();
    }
  } catch (err) {
    showError(err.message);
  }
});

// API key modal
els.btnChangeKey.addEventListener("click", () => {
  els.setupError.classList.add("hidden");
  els.setupKeyInput.value = "";
  els.setupModal.classList.remove("hidden");
  els.setupKeyInput.focus();
});

document.getElementById("btn-cancel-key")?.addEventListener("click", () => {
  els.setupModal.classList.add("hidden");
});

els.btnGetKey.addEventListener("click", () => {
  api("/api/desktop/open", {
    method: "POST",
    body: JSON.stringify({ target: "https://aistudio.google.com/apikey" }),
  }).catch(() => {
    window.open("https://aistudio.google.com/apikey", "_blank");
  });
});

els.btnSaveKey.addEventListener("click", async () => {
  const key = els.setupKeyInput.value.trim();
  if (!key) {
    els.setupError.textContent = "Please paste your Gemini API key.";
    els.setupError.classList.remove("hidden");
    return;
  }
  els.btnSaveKey.disabled = true;
  els.btnSaveKey.textContent = "Verifying...";
  els.setupError.classList.add("hidden");

  try {
    await api("/api/live/test-key", { method: "POST", body: JSON.stringify({ apiKey: key }) });
    await api("/api/config", { method: "POST", body: JSON.stringify({ apiKey: key }) });
    state.hasApiKey = true;
    els.keyStatusText.textContent = `Connected (${key.slice(0, 4)}...${key.slice(-4)})`;
    els.setupModal.classList.add("hidden");
    await startLiveSession();
  } catch (err) {
    els.setupError.textContent = err.message;
    els.setupError.classList.remove("hidden");
  } finally {
    els.btnSaveKey.disabled = false;
    els.btnSaveKey.textContent = "Verify & Start Seeing Me";
  }
});

// Boot
async function boot() {
  resizeCanvas();
  requestAnimationFrame(renderAvatarLoop);

  try {
    const data = await api("/api/config");
    state.config = data.config;
    state.advisors = data.advisors || [];
    state.hasApiKey = !!data.hasApiKey;
    state.maskedKey = data.maskedKey || "";
    state.micEnabled = data.config.micEnabled !== false;
    state.camEnabled = data.config.cameraEnabled !== false;

    els.selectVoice.value = data.config.voice || "Fola";
    els.selectLang.value = data.config.language || "en-US";
    els.toggleTopMost.checked = !!data.config.alwaysOnTop;
    els.btnPin.classList.toggle("active", !!data.config.alwaysOnTop);
    els.toggleAutoConnect.checked = data.config.autoConnect !== false;
    els.toggleAutoStart.checked = !!data.config.startWithWindows;
    els.customPrompt.value = data.config.customPrompt || "";
    els.keyStatusText.textContent = state.hasApiKey ? `Connected (${state.maskedKey})` : "Not connected";

    syncModeUI(data.config.windowMode || "floating");
    renderAdvisorCards();
    loadAvatarPortrait();
    updateMediaButtons();
    updateLiveButton();
    renderCaptions();

    if (!state.hasApiKey) {
      els.setupModal.classList.remove("hidden");
    } else if (data.config.autoConnect !== false) {
      startLiveSession();
    }
  } catch (err) {
    showError("Failed to initialize Lavisto Agent: " + err.message);
  }
}

boot();
