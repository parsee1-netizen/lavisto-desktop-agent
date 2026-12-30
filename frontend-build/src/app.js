import { GoogleGenAI, InteractionWebRTCTransport } from "@google/genai";

const SESSION_TOKEN = (() => {
  try {
    if (typeof window.__lavistoTakeToken === "function") {
      const tok = String(window.__lavistoTakeToken() || "");
      try { delete window.__lavistoTakeToken; } catch {}
      return tok;
    }
  } catch {}
  return "";
})();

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

  badgePrivacy: document.getElementById("badge-privacy"),
  badgeLearning: document.getElementById("badge-learning"),
  badgeCoachApp: document.getElementById("badge-coach-app"),
  badgeClearGuide: document.getElementById("badge-clear-guide"),
  badgeDroppedFile: document.getElementById("badge-dropped-file"),
  badgeKnownApp: document.getElementById("badge-known-app"),
  badgeScreenWatch: document.getElementById("badge-screen-watch"),
  badgeSysAudio: document.getElementById("badge-sys-audio"),
  badgeSubtitles: document.getElementById("badge-subtitles"),
  badgeMeetingMute: document.getElementById("badge-meeting-mute"),
  badgePtt: document.getElementById("badge-ptt"),
  badgeReminder: document.getElementById("badge-reminder"),
  dropOverlay: document.getElementById("drop-overlay"),

  // Floating AI Art Reference Card & Smart Clipboard Bar
  refImageCard: document.getElementById("ref-image-card"),
  refImageTitle: document.getElementById("ref-image-title"),
  btnRefClose: document.getElementById("btn-ref-close"),
  refImageImg: document.getElementById("ref-image-img"),
  btnRefPaint: document.getElementById("btn-ref-paint"),
  btnRefTrace: document.getElementById("btn-ref-trace"),
  clipboardPillBar: document.getElementById("clipboard-pill-bar"),
  clipPreviewText: document.getElementById("clip-preview-text"),
  btnClipClose: document.getElementById("btn-clip-close"),

  dragHandle: document.getElementById("drag-handle"),
  btnPrivacyPause: document.getElementById("btn-privacy-pause"),
  btnPin: document.getElementById("btn-pin"),
  btnMini: document.getElementById("btn-mode-mini"),
  btnFloating: document.getElementById("btn-mode-floating"),
  btnDocked: document.getElementById("btn-mode-docked"),
  btnStudio: document.getElementById("btn-mode-studio"),
  btnHideTray: document.getElementById("btn-hide-tray"),
  btnQuit: document.getElementById("btn-quit"),

  updateBanner: document.getElementById("update-banner"),
  updateBannerText: document.getElementById("update-banner-text"),
  btnDownloadUpdate: document.getElementById("btn-download-update"),

  btnLive: document.getElementById("btn-live"),
  btnLiveLabel: document.getElementById("btn-live-label"),
  btnMic: document.getElementById("btn-mic"),
  btnCam: document.getElementById("btn-cam"),
  btnScreen: document.getElementById("btn-screen"),
  btnSnip: document.getElementById("btn-snip"),
  btnSysAudio: document.getElementById("btn-sys-audio"),
  btnLearn: document.getElementById("btn-learn"),

  chatForm: document.getElementById("chat-form"),
  chatInput: document.getElementById("chat-input"),
  btnAttach: document.getElementById("btn-attach"),
  fileAttachInput: document.getElementById("file-attach-input"),

  // Studio Tab 1: Companion
  advisorGrid: document.getElementById("advisor-grid"),
  avatarUpload: document.getElementById("avatar-upload"),
  selectVoice: document.getElementById("select-voice"),
  selectLang: document.getElementById("select-lang"),
  selectVoiceSensitivity: document.getElementById("select-voice-sensitivity"),
  toggleProactive: document.getElementById("toggle-proactive"),
  togglePtt: document.getElementById("toggle-ptt"),
  inputWakeword: document.getElementById("input-wakeword"),
  customPrompt: document.getElementById("custom-prompt"),

  // Studio Tab 2: Learned Skills, Briefing, Routines, Art, Files, Memory, Reminders & Notes
  learnStepCounter: document.getElementById("learn-step-counter"),
  learnGoalInput: document.getElementById("learn-goal-input"),
  btnLearnStudio: document.getElementById("btn-learn-studio"),
  toggleAutoCoach: document.getElementById("toggle-auto-coach"),
  toggleUiControl: document.getElementById("toggle-ui-control"),
  workflowList: document.getElementById("workflow-list"),
  toggleBriefing: document.getElementById("toggle-briefing"),
  inputBriefingTime: document.getElementById("input-briefing-time"),
  inputBriefingTopics: document.getElementById("input-briefing-topics"),
  btnBriefingNow: document.getElementById("btn-briefing-now"),
  routineList: document.getElementById("routine-list"),
  routineForm: document.getElementById("routine-form"),
  routineName: document.getElementById("routine-name"),
  routineApps: document.getElementById("routine-apps"),
  artForm: document.getElementById("art-form"),
  artPromptInput: document.getElementById("art-prompt-input"),
  btnArtGenerate: document.getElementById("btn-art-generate"),
  fileSearchForm: document.getElementById("file-search-form"),
  fileSearchInput: document.getElementById("file-search-input"),
  fileSearchList: document.getElementById("file-search-list"),
  memoryCount: document.getElementById("memory-count"),
  memoryForm: document.getElementById("memory-form"),
  memoryInput: document.getElementById("memory-input"),
  memoryList: document.getElementById("memory-list"),
  reminderForm: document.getElementById("reminder-form"),
  reminderMsg: document.getElementById("reminder-msg"),
  reminderMin: document.getElementById("reminder-min"),
  reminderList: document.getElementById("reminder-list"),
  notesList: document.getElementById("notes-list"),
  btnOpenNotesFolder: document.getElementById("btn-open-notes-folder"),

  // Studio Tab 3: Transcript
  transcriptList: document.getElementById("transcript-list"),
  btnCopyTranscript: document.getElementById("btn-copy-transcript"),
  btnSaveTranscript: document.getElementById("btn-save-transcript"),
  btnClearTranscript: document.getElementById("btn-clear-transcript"),

  // Studio Tab 4: Privacy, Desktop, Copilot, Subtitles, Audio, Wellness, Usage, Devices & Updates
  privacyStatusPill: document.getElementById("privacy-status-pill"),
  btnPrivacyStudio: document.getElementById("btn-privacy-studio"),
  toggleAllowCam: document.getElementById("toggle-allow-cam"),
  toggleAllowMic: document.getElementById("toggle-allow-mic"),
  toggleAllowScreen: document.getElementById("toggle-allow-screen"),
  toggleAllowClipboard: document.getElementById("toggle-allow-clipboard"),
  toggleSensitiveMask: document.getElementById("toggle-sensitive-mask"),
  toggleConfirmAIActions: document.getElementById("toggle-confirm-ai-actions"),
  inputNeverWatch: document.getElementById("input-never-watch"),
  btnAddNeverWatch: document.getElementById("btn-add-never-watch"),
  btnBlockActiveApp: document.getElementById("btn-block-active-app"),
  neverWatchList: document.getElementById("never-watch-list"),
  firstRunPrivacyModal: document.getElementById("first-run-privacy-modal"),
  onboardCamera: document.getElementById("onboard-camera"),
  onboardMic: document.getElementById("onboard-mic"),
  onboardScreen: document.getElementById("onboard-screen"),
  onboardAutoConnect: document.getElementById("onboard-autoconnect"),
  onboardConfirmAI: document.getElementById("onboard-confirm-ai"),
  btnOnboardSave: document.getElementById("btn-onboard-save"),
  btnOnboardAllOff: document.getElementById("btn-onboard-all-off"),
  sentCountsBar: document.getElementById("sent-counts-bar"),
  sentLogList: document.getElementById("sent-log-list"),
  btnRefreshSent: document.getElementById("btn-refresh-sent"),
  btnClearSent: document.getElementById("btn-clear-sent"),
  lessonSubjectInput: document.getElementById("lesson-subject-input"),
  btnLessonStart: document.getElementById("btn-lesson-start"),
  btnLessonFinish: document.getElementById("btn-lesson-finish"),
  lessonActiveBanner: document.getElementById("lesson-active-banner"),
  lessonCount: document.getElementById("lesson-count"),
  lessonRecapList: document.getElementById("lesson-recap-list"),
  toggleCopilotTakeover: document.getElementById("toggle-copilot-takeover"),
  copilotStatusPill: document.getElementById("copilot-status-pill"),
  btnDockCopilot: document.getElementById("btn-dock-copilot"),
  btnCopilotKeySettings: document.getElementById("btn-copilot-key-settings"),
  toggleTopMost: document.getElementById("toggle-topmost"),
  toggleFrameless: document.getElementById("toggle-frameless"),
  sliderOpacity: document.getElementById("slider-opacity"),
  opacityVal: document.getElementById("opacity-val"),
  toggleSubtitles: document.getElementById("toggle-subtitles"),
  selectTranslateLang: document.getElementById("select-translate-lang"),
  toggleSysAudio: document.getElementById("toggle-sys-audio"),
  toggleSmartClipboard: document.getElementById("toggle-smart-clipboard"),
  toggleWellness: document.getElementById("toggle-wellness"),
  btnWellnessNow: document.getElementById("btn-wellness-now"),
  btnSnipStudio: document.getElementById("btn-snip-studio"),
  toggleAutoMute: document.getElementById("toggle-automute"),
  toggleAutoConnect: document.getElementById("toggle-autoconnect"),
  toggleAutoStart: document.getElementById("toggle-autostart"),
  toggleStartMinimized: document.getElementById("toggle-start-minimized"),
  snapCornerRow: document.getElementById("snap-corner-row"),
  planBadge: document.getElementById("plan-badge"),
  statLiveMins: document.getElementById("stat-live-mins"),
  statAiHealth: document.getElementById("stat-ai-health"),
  statEstCost: document.getElementById("stat-est-cost"),
  quotaStatusLine: document.getElementById("quota-status-line"),
  accountMetaLine: document.getElementById("account-meta-line"),
  btnExportUsageCsv: document.getElementById("btn-export-usage-csv"),
  btnExportUsageJson: document.getElementById("btn-export-usage-json"),
  btnResetLicense: document.getElementById("btn-reset-license"),
  licenseEmailInput: document.getElementById("license-email-input"),
  licenseKeyInput: document.getElementById("license-key-input"),
  btnActivateLicense: document.getElementById("btn-activate-license"),
  selectCamDevice: document.getElementById("select-cam-device"),
  selectMicDevice: document.getElementById("select-mic-device"),
  selectSpkDevice: document.getElementById("select-spk-device"),
  inputCustomApps: document.getElementById("input-custom-apps"),
  keyStatusText: document.getElementById("key-status-text"),
  btnChangeKey: document.getElementById("btn-change-key"),
  versionText: document.getElementById("version-text"),
  btnCheckUpdate: document.getElementById("btn-check-update"),
  selectUpdateChannel: document.getElementById("select-update-channel"),
  btnSaveSettings: document.getElementById("btn-save-settings"),

  // Setup Modal
  setupModal: document.getElementById("setup-modal"),
  setupKeyInput: document.getElementById("setup-api-key"),
  setupError: document.getElementById("setup-error"),
  btnGetKey: document.getElementById("btn-get-key"),
  btnSaveKey: document.getElementById("btn-save-key"),
  btnCancelKey: document.getElementById("btn-cancel-key"),

  // Sensor Activity Strip, Emergency Stop & Explicit Consent Modal
  btnEmergencyStop: document.getElementById("btn-emergency-stop"),
  btnEmergencyStopStudio: document.getElementById("btn-emergency-stop-studio"),
  btnRevokeConsents: document.getElementById("btn-revoke-consents"),
  btnRefreshAudit: document.getElementById("btn-refresh-audit"),
  auditLogList: document.getElementById("audit-log-list"),
  toggleUiControlPrivacy: document.getElementById("toggle-ui-control-privacy"),
  screenConsentHint: document.getElementById("screen-consent-hint"),
  clipboardConsentHint: document.getElementById("clipboard-consent-hint"),
  automationConsentHint: document.getElementById("automation-consent-hint"),
  indCam: document.getElementById("ind-cam"),
  indCamLabel: document.getElementById("ind-cam-label"),
  indMic: document.getElementById("ind-mic"),
  indMicLabel: document.getElementById("ind-mic-label"),
  indScreen: document.getElementById("ind-screen"),
  indScreenLabel: document.getElementById("ind-screen-label"),
  indAuto: document.getElementById("ind-auto"),
  indAutoLabel: document.getElementById("ind-auto-label"),
  consentModal: document.getElementById("consent-modal"),
  consentTitle: document.getElementById("consent-title"),
  consentSubtitle: document.getElementById("consent-subtitle"),
  consentBullets: document.getElementById("consent-bullets"),
  btnConsentAccept: document.getElementById("btn-consent-accept"),
  btnConsentCancel: document.getElementById("btn-consent-cancel"),
};

const state = {
  config: null,
  version: "2.7.0",
  advisors: [],
  hasApiKey: false,
  maskedKey: "",
  isLive: false,
  isConnecting: false,
  micEnabled: true,
  camEnabled: true,
  screenWatch: false,
  screenCaptureActive: false,
  automationActive: false,
  emergencyStopped: false,
  sysAudioEnabled: false,
  sysAudioAbort: null,
  mixDest: null,
  mixNextPlayTime: 0,
  learningActive: false,
  learningSaving: false,
  meetingMuted: false,
  meetingApp: "",
  sensitiveActive: false,
  sensitiveApp: "",
  pttHeld: false,
  mediaStream: null,
  session: null,
  transport: null,
  interactionId: null,
  authToken: null,
  shouldStayLive: false,
  latestDownloadUrl: "",
  latestVersion: "",
  latestSha256: "",
  droppedFile: null,
  currentArt: null,

  // Real-photo avatar animation state
  avatarImg: new Image(),
  avatarLoaded: false,
  audioCtx: null,
  remoteAnalyser: null,
  remoteBuf: null,
  localAnalyser: null,
  localBuf: null,
  voiceEnergy: 0,
  smoothEnergy: 0,
  mouthOpen: 0,
  lipCanvas: null,
  lipCtx: null,
  userVoiceEnergy: 0,
  smoothUserEnergy: 0,
  blinkProgress: 0,
  blinking: false,
  nextBlinkAt: performance.now() + 2600,

  // Captions & full transcript
  captions: new Map(),
  transcript: [], // { id, source, text, time }
  lastSubtitleSent: "",
  lastSubtitleAt: 0,

  // Timers
  screenWatchTimer: null,
  desktopPollTimer: null,
  reminderPollTimer: null,
  reconnectTimer: null,
  tokenRenewTimer: null,
  tokenExpiresAt: 0,
  clipHideTimer: null,
  wellnessTimer: null,
  usageHeartbeatTimer: null,
  reconnectAttempt: 0,
  recentToolCallIds: new Set(),
  lastActiveApp: "",
  coachedApps: new Set(),
  activeCoachApp: null, // { key, label, isPaint }
  reminders: [],
};

async function api(path, opts = {}) {
  const headers = {
    "Content-Type": "application/json",
    ...(opts.headers || {}),
  };
  if (SESSION_TOKEN) {
    headers["X-Lavisto-Token"] = SESSION_TOKEN;
  }
  const res = await fetch(path, {
    ...opts,
    headers,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Request failed (${res.status})`);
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
  toastTimer = setTimeout(() => els.toolToast.classList.add("hidden"), 3400);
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
  els.btnDocked.classList.toggle("active", mode === "docked");
  els.btnStudio.classList.toggle("active", mode === "studio");
  resizeCanvas();
}
window.__lavistoSyncMode = syncModeUI;

function computeEffectiveMicOn() {
  if (state.config?.privacyPaused || state.config?.allowMicrophone === false) return false;
  if (!state.micEnabled) return false;
  if (state.meetingMuted) return false;
  if (state.config?.pushToTalk && !state.pttHeld) return false;
  return true;
}

function applyEffectiveMicState() {
  const active = computeEffectiveMicOn();
  if (state.transport) {
    try { state.transport.setAudioEnabled(active || state.sysAudioEnabled); } catch {}
  }
  if (state.mediaStream) {
    for (const t of state.mediaStream.getAudioTracks()) {
      t.enabled = active;
    }
  }
  updateMediaButtons();
}

function updateMediaButtons() {
  const effMic = computeEffectiveMicOn();
  els.btnMic.classList.toggle("off", !effMic);
  els.btnMic.querySelector(".ico-on").classList.toggle("hidden", !effMic);
  els.btnMic.querySelector(".ico-off").classList.toggle("hidden", effMic);

  els.btnCam.classList.toggle("off", !state.camEnabled);
  els.btnCam.querySelector(".ico-on").classList.toggle("hidden", !state.camEnabled);
  els.btnCam.querySelector(".ico-off").classList.toggle("hidden", state.camEnabled);

  els.btnScreen.classList.toggle("active-glow", state.screenWatch);
  els.badgeScreenWatch.classList.toggle("hidden", !state.screenWatch);
  els.btnSysAudio?.classList.toggle("active-glow", state.sysAudioEnabled);
  els.badgeSysAudio?.classList.toggle("hidden", !state.sysAudioEnabled);
  els.badgeSubtitles?.classList.toggle("hidden", !state.config?.subtitleOverlay);
  els.badgeMeetingMute.classList.toggle("hidden", !state.meetingMuted);
  if (state.meetingMuted) {
    els.badgeMeetingMute.textContent = `MUTED · ${state.meetingApp || "MEETING"}`;
  }
  els.badgePtt.classList.toggle("hidden", !state.config?.pushToTalk);
  if (state.config?.pushToTalk) {
    els.badgePtt.textContent = state.pttHeld ? "TALKING..." : "HOLD SPACE TO TALK";
  }

  const hasLiveVideo = state.camEnabled && !!state.mediaStream?.getVideoTracks().some((t) => t.readyState === "live" && t.enabled);
  els.pipOff.classList.toggle("hidden", hasLiveVideo);
  els.pipBadge.classList.toggle("hidden", !hasLiveVideo);
  els.pipBadge.textContent = "CAM LIVE";
  updateSensorActivityIndicators();
}

function updateSensorActivityIndicators() {
  const cfg = state.config || {};
  const paused = !!cfg.privacyPaused;
  const hasLiveVideo = !paused && cfg.allowCamera !== false && state.camEnabled &&
    !!state.mediaStream?.getVideoTracks().some((t) => t.readyState === "live" && t.enabled);
  const hasLiveAudioTrack = !!state.mediaStream?.getAudioTracks().some((t) => t.readyState === "live");
  const effMic = computeEffectiveMicOn();
  const micActive = !paused && hasLiveAudioTrack && effMic;
  const screenActive = !paused && cfg.allowScreenCapture !== false && (state.screenWatch || state.screenCaptureActive);

  if (els.indCam && els.indCamLabel) {
    els.indCam.className = "sensor-pill " + (paused ? "sensor-paused" : hasLiveVideo ? "sensor-cam-live" : "sensor-off");
    els.indCamLabel.textContent = paused
      ? "CAM PAUSED"
      : cfg.allowCamera === false
        ? "CAM BLOCKED"
        : hasLiveVideo
          ? "CAM ACTIVE"
          : "CAM OFF";
  }

  if (els.indMic && els.indMicLabel) {
    els.indMic.className = "sensor-pill " + (paused ? "sensor-paused" : micActive ? "sensor-mic-live" : "sensor-off");
    els.indMicLabel.textContent = paused
      ? "MIC PAUSED"
      : cfg.allowMicrophone === false
        ? "MIC BLOCKED"
        : micActive
          ? "MIC LIVE"
          : hasLiveAudioTrack
            ? "MIC MUTED"
            : "MIC OFF";
  }

  if (els.indScreen && els.indScreenLabel) {
    els.indScreen.className = "sensor-pill " + (paused ? "sensor-paused" : screenActive ? "sensor-screen-live" : "sensor-off");
    els.indScreenLabel.textContent = paused
      ? "SCREEN PAUSED"
      : cfg.allowScreenCapture === false
        ? "SCREEN BLOCKED"
        : state.screenWatch
          ? "SCREEN WATCHING"
          : state.screenCaptureActive
            ? "SCREEN CAPTURE"
            : "SCREEN OFF";
  }

  if (els.indAuto && els.indAutoLabel) {
    const showAuto = !paused && (state.automationActive || !!cfg.allowUIControl);
    els.indAuto.classList.toggle("hidden", !showAuto);
    if (showAuto) {
      els.indAutoLabel.textContent = state.automationActive ? "AUTOMATION · STOP" : "AUTO ARMED · STOP";
    }
  }
  els.btnEmergencyStop?.classList.toggle("estop-active", !!(state.automationActive || state.config?.allowUIControl));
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
    btn.addEventListener("click", async () => {
      const prevAdvisor = state.config.advisorId;
      const prevVoice = state.config.voice;
      state.config.advisorId = adv.id;
      if (adv.voice && adv.id !== "custom") {
        state.config.voice = adv.voice;
        els.selectVoice.value = adv.voice;
      }
      renderAdvisorCards();
      loadAvatarPortrait();

      try {
        await api("/api/config", {
          method: "POST",
          body: JSON.stringify({
            advisorId: state.config.advisorId,
            voice: state.config.voice,
          }),
        });
        if (state.isLive && (prevAdvisor !== state.config.advisorId || prevVoice !== state.config.voice)) {
          showToolToast(`Switching to ${adv.name} (${state.config.voice} voice)...`);
          await stopLiveSession();
          await startLiveSession(false);
        } else {
          showToolToast(`Selected ${adv.name} (${state.config.voice} voice)`);
        }
      } catch (err) {
        showError(err.message);
      }
    });
    els.advisorGrid.appendChild(btn);
  }
}

// =========================================================================
// Captions & Scrollable Full Transcript
// =========================================================================
function upsertTranscript(id, source, text, isDelta = false) {
  const existing = state.transcript.find((t) => t.id === id);
  if (existing) {
    existing.text = isDelta ? existing.text + text : text;
  } else {
    state.transcript.push({
      id,
      source,
      text,
      time: new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }),
    });
    if (state.transcript.length > 200) state.transcript.shift();
  }
  renderTranscript();
}

function renderTranscript() {
  if (!state.transcript.length) {
    els.transcriptList.innerHTML = `<div class="empty-state">Your live conversation transcript will appear here.</div>`;
    return;
  }
  const advName = resolveCurrentAdvisor().name;
  els.transcriptList.innerHTML = "";
  for (const m of state.transcript) {
    if (!m.text || !m.text.trim()) continue;
    const div = document.createElement("div");
    div.className = `transcript-msg ${m.source === "user" ? "user" : "model"}`;
    div.innerHTML = `
      <div class="transcript-meta">
        <span>${m.source === "user" ? "You" : advName}</span>
        <span>${m.time}</span>
      </div>
      <div></div>
    `;
    div.lastElementChild.textContent = m.text.trim();
    els.transcriptList.appendChild(div);
  }
  els.transcriptList.scrollTop = els.transcriptList.scrollHeight;
}

function pushSubtitleOverlay(speaker, text, force = false) {
  if (!state.config?.subtitleOverlay) return;
  const clean = String(text || "").trim();
  const payloadKey = `${speaker}|${clean}`;
  const now = Date.now();
  if (!force && (payloadKey === state.lastSubtitleSent || now - state.lastSubtitleAt < 180)) {
    return;
  }
  state.lastSubtitleSent = payloadKey;
  state.lastSubtitleAt = now;
  api("/api/desktop/subtitle", {
    method: "POST",
    body: JSON.stringify({ enabled: true, speaker, text: clean }),
  }).catch(() => {});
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

  if (state.config?.subtitleOverlay && items.length > 0) {
    const latest = items[items.length - 1];
    const speaker = latest.source === "user" ? "You" : resolveCurrentAdvisor().name;
    pushSubtitleOverlay(speaker, latest.text.trim(), false);
  }
}

// =========================================================================
// Living Real-Photo Canvas Renderer (Breathing, Eye Blink, Nods & Voice Motion)
// =========================================================================
const ctx = els.avatarCanvas.getContext("2d");

function resizeCanvas() {
  const rect = els.avatarCanvas.parentElement.getBoundingClientRect();
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  els.avatarCanvas.width = Math.max(1, Math.floor(rect.width * dpr));
  els.avatarCanvas.height = Math.max(1, Math.floor(rect.height * dpr));
}
window.addEventListener("resize", resizeCanvas);

function sampleAnalyser(analyser, buf, prev, gain) {
  if (!analyser || !buf) return prev * 0.84;
  analyser.getByteFrequencyData(buf);
  let sum = 0;
  const count = Math.min(36, buf.length);
  for (let i = 1; i < count; i++) sum += buf[i];
  return Math.min(1, (sum / (count * 255)) * gain);
}

const barSpans = Array.from(els.voiceBars.querySelectorAll("span"));

const ADVISOR_LANDMARKS = {
  maya:  { mx: 0.500, my: 0.471, mw: 0.145, chinY: 0.548, lx: 0.415, rx: 0.568, ey: 0.354, erx: 0.044, lidRGB: "184, 134, 108" },
  kael:  { mx: 0.488, my: 0.461, mw: 0.168, chinY: 0.556, lx: 0.402, rx: 0.562, ey: 0.334, erx: 0.046, lidRGB: "188, 138, 110" },
  elena: { mx: 0.460, my: 0.474, mw: 0.162, chinY: 0.558, lx: 0.373, rx: 0.552, ey: 0.334, erx: 0.046, lidRGB: "198, 150, 124" },
};

function sampleSpeechMouthEnergy(analyser, buf) {
  if (!analyser || !buf) return 0;
  analyser.getByteFrequencyData(buf);
  // Focus on vocal formant bands (roughly 250Hz - 3.2kHz) for responsive syllable articulation
  let sum = 0;
  const start = 2;
  const end = Math.min(28, buf.length);
  for (let i = start; i < end; i++) sum += buf[i];
  const avg = sum / Math.max(1, (end - start) * 255);
  return Math.min(1, Math.max(0, (avg - 0.03) * 3.1));
}

function renderAvatarLoop(now) {
  requestAnimationFrame(renderAvatarLoop);
  const w = els.avatarCanvas.width;
  const h = els.avatarCanvas.height;
  if (w < 2 || h < 2) return;

  state.voiceEnergy = sampleAnalyser(state.remoteAnalyser, state.remoteBuf, state.voiceEnergy, 2.5);
  state.smoothEnergy += (state.voiceEnergy - state.smoothEnergy) * 0.25;

  const rawMouth = state.isLive ? sampleSpeechMouthEnergy(state.remoteAnalyser, state.remoteBuf) : 0;
  // Crisp fast attack on syllable onset, smooth natural close on release
  const mouthLerp = rawMouth > state.mouthOpen ? 0.45 : 0.24;
  state.mouthOpen += (rawMouth - state.mouthOpen) * mouthLerp;
  if (state.mouthOpen < 0.015) state.mouthOpen = 0;

  state.userVoiceEnergy = sampleAnalyser(state.localAnalyser, state.localBuf, state.userVoiceEnergy, 2.0);
  state.smoothUserEnergy += (state.userVoiceEnergy - state.smoothUserEnergy) * 0.22;

  const speaking = state.isLive && state.smoothEnergy > 0.065;
  const listeningNod = state.isLive && !speaking && state.smoothUserEnergy > 0.08;

  if (state.isLive) {
    if (state.meetingMuted) {
      setStatus("idle", "Muted · Meeting");
    } else {
      setStatus(speaking ? "speaking" : "live", speaking ? "Speaking" : "Seeing & Listening");
    }
  }

  // Update voice visualizer bars
  els.voiceBars.classList.toggle("active", state.isLive);
  const barEnergy = Math.max(state.smoothEnergy, state.smoothUserEnergy * 0.55);
  for (let i = 0; i < barSpans.length; i++) {
    const wave = Math.sin(now * 0.013 + i * 0.85) * 0.5 + 0.5;
    const bh = state.isLive ? Math.max(3, Math.round(3 + barEnergy * 11 * (0.45 + wave * 0.75))) : 3;
    barSpans[i].style.height = `${bh}px`;
  }

  ctx.clearRect(0, 0, w, h);
  ctx.fillStyle = "#0e111a";
  ctx.fillRect(0, 0, w, h);
  if (!state.avatarLoaded) return;

  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = "high";

  const img = state.avatarImg;
  const imgRatio = img.width / img.height;
  const canvasRatio = w / h;

  const t = now * 0.001;
  const breathY = Math.sin(t * 1.35) * (h * 0.005);
  const nodY = listeningNod ? Math.sin(t * 4.2) * (h * 0.005) * state.smoothUserEnergy : 0;
  const swayX = Math.sin(t * 0.62) * (w * 0.004) + Math.sin(t * 4.1) * (w * 0.003 * state.smoothEnergy);
  const speakLift = -state.smoothEnergy * (h * 0.006);
  const zoom = 1 + Math.sin(t * 1.35) * 0.0035 + state.smoothEnergy * 0.012;
  const tilt = Math.sin(t * 0.52) * 0.005 + Math.sin(t * 3.6) * 0.0065 * state.smoothEnergy;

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
  const cy = h * 0.48 + breathY + speakLift + nodY;
  const imgLeft = -finalW * 0.5;
  const imgTop = -finalH * 0.47;

  ctx.save();
  ctx.translate(cx, cy);
  ctx.rotate(tilt);
  ctx.drawImage(img, imgLeft, imgTop, finalW, finalH);

  const advId = state.config?.advisorId || "maya";
  const lm = ADVISOR_LANDMARKS[advId];

  // Crisp 1:1 un-stretched feathered lower-lip/chin drop + realistic mouth aperture
  if (lm && state.mouthOpen > 0.025) {
    const open = Math.min(1, state.mouthOpen * (0.86 + 0.14 * Math.sin(t * 21.0)));
    const mx = imgLeft + finalW * lm.mx;
    const my = imgTop + finalH * lm.my;
    const halfW = finalW * lm.mw * 0.5;
    const jawDrop = open * finalH * 0.015;

    // 1. Render sharp 1:1 lower-lip & chin patch on offscreen canvas with soft outer feather (ZERO stretch blur!)
    const patchW = Math.max(24, Math.ceil(halfW * 2.55));
    const patchH = Math.max(20, Math.ceil(finalH * (lm.chinY - lm.my + 0.032)));
    if (!state.lipCanvas) {
      state.lipCanvas = document.createElement("canvas");
      state.lipCtx = state.lipCanvas.getContext("2d");
    }
    if (state.lipCanvas.width !== patchW || state.lipCanvas.height !== patchH) {
      state.lipCanvas.width = patchW;
      state.lipCanvas.height = patchH;
    }
    const lctx = state.lipCtx;
    lctx.clearRect(0, 0, patchW, patchH);
    lctx.globalCompositeOperation = "source-over";
    lctx.imageSmoothingEnabled = true;
    lctx.imageSmoothingQuality = "high";

    const srcX = (lm.mx - (patchW / finalW) * 0.5) * img.width;
    const srcY = lm.my * img.height;
    const srcW = (patchW / finalW) * img.width;
    const srcH = (patchH / finalH) * img.height;
    lctx.drawImage(img, srcX, srcY, srcW, srcH, 0, 0, patchW, patchH);

    // Feather left/right/bottom smoothly while keeping the upper lip seam crisp
    lctx.globalCompositeOperation = "destination-in";
    const maskGrad = lctx.createRadialGradient(
      patchW * 0.5, patchH * 0.16, patchW * 0.16,
      patchW * 0.5, patchH * 0.34, patchW * 0.52
    );
    maskGrad.addColorStop(0, "rgba(0,0,0,1)");
    maskGrad.addColorStop(0.62, "rgba(0,0,0,0.95)");
    maskGrad.addColorStop(1, "rgba(0,0,0,0)");
    lctx.fillStyle = maskGrad;
    lctx.fillRect(0, 0, patchW, patchH);
    lctx.globalCompositeOperation = "source-over";

    // Draw the un-stretched sharp chin/lower-lip shifted cleanly downward
    ctx.drawImage(state.lipCanvas, mx - patchW * 0.5, my + jawDrop, patchW, patchH);

    // 2. Crisp anatomical mouth opening tucked cleanly between upper & dropped lower lip
    const cornerW = halfW * 0.84;
    const upperArch = jawDrop * 0.14;
    const lowerDip = jawDrop * 1.16;

    ctx.save();
    ctx.beginPath();
    ctx.moveTo(mx - cornerW, my + 0.5);
    ctx.quadraticCurveTo(mx, my - upperArch, mx + cornerW, my + 0.5);
    ctx.quadraticCurveTo(mx, my + lowerDip, mx - cornerW, my + 0.5);
    ctx.closePath();

    const cavGrad = ctx.createRadialGradient(
      mx, my + lowerDip * 0.35, 1,
      mx, my + lowerDip * 0.45, cornerW * 0.95
    );
    cavGrad.addColorStop(0, "rgba(22, 7, 9, 0.96)");
    cavGrad.addColorStop(0.75, "rgba(44, 15, 19, 0.92)");
    cavGrad.addColorStop(1, "rgba(68, 26, 30, 0.55)");
    ctx.fillStyle = cavGrad;
    ctx.fill();

    // Subtle warm upper-teeth hint when speaking on wider vowels
    if (open > 0.34) {
      ctx.clip();
      const teethAlpha = Math.min(0.42, (open - 0.32) * 0.65);
      const teethH = Math.max(1.2, jawDrop * 0.32);
      const tGrad = ctx.createLinearGradient(0, my - upperArch, 0, my + teethH);
      tGrad.addColorStop(0, `rgba(185, 168, 158, ${teethAlpha * 0.6})`);
      tGrad.addColorStop(0.5, `rgba(232, 222, 214, ${teethAlpha})`);
      tGrad.addColorStop(1, `rgba(210, 198, 190, ${teethAlpha * 0.7})`);
      ctx.fillStyle = tGrad;
      ctx.beginPath();
      ctx.ellipse(mx, my + teethH * 0.35, cornerW * 0.48, teethH * 0.65, 0, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.restore();
  }

  // Natural periodic soft eyelid blink aligned to each advisor's exact eyes
  if (lm) {
    if (!state.blinking && now >= state.nextBlinkAt) {
      state.blinking = true;
      state.blinkProgress = 0;
    }
    if (state.blinking) {
      state.blinkProgress += 0.19;
      const amt = Math.sin(Math.min(1, state.blinkProgress) * Math.PI);
      if (amt > 0.02) {
        const eyeY = imgTop + finalH * lm.ey;
        const leftX = imgLeft + finalW * lm.lx;
        const rightX = imgLeft + finalW * lm.rx;
        const eyeRx = finalW * lm.erx;
        const eyeRy = finalH * 0.0115 * amt;
        ctx.save();
        ctx.fillStyle = `rgba(${lm.lidRGB}, ${0.88 * amt})`;
        ctx.beginPath();
        ctx.ellipse(leftX, eyeY, eyeRx, eyeRy, 0, 0, Math.PI * 2);
        ctx.ellipse(rightX, eyeY, eyeRx, eyeRy, 0, 0, Math.PI * 2);
        ctx.fill();
        ctx.strokeStyle = `rgba(34, 24, 20, ${0.55 * amt})`;
        ctx.lineWidth = Math.max(1, finalW * 0.003);
        ctx.beginPath();
        ctx.moveTo(leftX - eyeRx * 0.9, eyeY + eyeRy * 0.35);
        ctx.quadraticCurveTo(leftX, eyeY + eyeRy * 0.9, leftX + eyeRx * 0.9, eyeY + eyeRy * 0.35);
        ctx.moveTo(rightX - eyeRx * 0.9, eyeY + eyeRy * 0.35);
        ctx.quadraticCurveTo(rightX, eyeY + eyeRy * 0.9, rightX + eyeRx * 0.9, eyeY + eyeRy * 0.35);
        ctx.stroke();
        ctx.restore();
      }
      if (state.blinkProgress >= 1) {
        state.blinking = false;
        state.nextBlinkAt = now + 2900 + Math.random() * 3400;
      }
    }
  }

  ctx.restore();

  // Warm dynamic studio rim-glow reactive to speaking voice
  const glowAlpha = 0.07 + state.smoothEnergy * 0.28;
  const grad = ctx.createRadialGradient(w * 0.5, h * 0.38, w * 0.12, w * 0.5, h * 0.5, Math.max(w, h) * 0.72);
  grad.addColorStop(0, "rgba(0,0,0,0)");
  grad.addColorStop(0.7, "rgba(11, 13, 20, 0.16)");
  grad.addColorStop(1, `rgba(245, 169, 98, ${speaking ? glowAlpha : 0.04})`);
  ctx.fillStyle = grad;
  ctx.fillRect(0, 0, w, h);

  const bottomGrad = ctx.createLinearGradient(0, h * 0.58, 0, h);
  bottomGrad.addColorStop(0, "rgba(11, 13, 20, 0)");
  bottomGrad.addColorStop(1, "rgba(11, 13, 20, 0.88)");
  ctx.fillStyle = bottomGrad;
  ctx.fillRect(0, h * 0.58, w, h * 0.42);
}

// =========================================================================
// Media Devices, Camera/Mic Capture & Audio Analysers
// =========================================================================
async function refreshMediaDevices() {
  if (!navigator.mediaDevices?.enumerateDevices) return;
  try {
    const devices = await navigator.mediaDevices.enumerateDevices();
    const fill = (sel, kind, defLabel, savedId) => {
      const list = devices.filter((d) => d.kind === kind);
      sel.innerHTML = `<option value="">${defLabel}</option>`;
      for (const d of list) {
        const opt = document.createElement("option");
        opt.value = d.deviceId;
        opt.textContent = d.label || `${defLabel} (${d.deviceId.slice(0, 6)})`;
        if (savedId && d.deviceId === savedId) opt.selected = true;
        sel.appendChild(opt);
      }
    };
    fill(els.selectCamDevice, "videoinput", "Default Webcam", state.config?.cameraDeviceId);
    fill(els.selectMicDevice, "audioinput", "Default Microphone", state.config?.micDeviceId);
    fill(els.selectSpkDevice, "audiooutput", "Default Output", state.config?.speakerDeviceId);
  } catch {}
}

async function applySpeakerDevice() {
  const sinkId = state.config?.speakerDeviceId;
  if (sinkId && typeof els.remoteAudio.setSinkId === "function") {
    try { await els.remoteAudio.setSinkId(sinkId); } catch {}
  }
}

let deviceChangeTimer = null;
if (navigator.mediaDevices?.addEventListener) {
  navigator.mediaDevices.addEventListener("devicechange", () => {
    clearTimeout(deviceChangeTimer);
    deviceChangeTimer = setTimeout(() => {
      refreshMediaDevices();
    }, 400);
  });
}

async function ensureLocalMedia(forceRebuild = false) {
  const paused = !!state.config?.privacyPaused;
  const wantAudio = !paused && state.config?.allowMicrophone !== false;
  const wantVideo = !paused && state.config?.allowCamera !== false && state.camEnabled;

  if (!forceRebuild && state.mediaStream) {
    const hasLiveAudio = state.mediaStream.getAudioTracks().some((t) => t.readyState === "live");
    const hasLiveVideo = state.mediaStream.getVideoTracks().some((t) => t.readyState === "live");
    if (hasLiveAudio === wantAudio && hasLiveVideo === wantVideo) {
      return state.mediaStream;
    }
  }
  if (state.mediaStream) {
    for (const t of state.mediaStream.getTracks()) {
      try { t.stop(); } catch {}
    }
    state.mediaStream = null;
  }

  // If both mic and camera are blocked/disabled, NEVER invoke getUserMedia at all.
  if (!wantAudio && !wantVideo) {
    state.mediaStream = new MediaStream();
    state.localAnalyser = null;
    if (els.localVideo) els.localVideo.srcObject = null;
    applyEffectiveMicState();
    return state.mediaStream;
  }

  let audioConstraint = false;
  if (wantAudio) {
    audioConstraint = {
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
      channelCount: { ideal: 1 },
      sampleRate: { ideal: 16000 },
    };
    if (state.config?.micDeviceId) {
      audioConstraint.deviceId = { ideal: state.config.micDeviceId };
    }
  }

  let videoConstraint = false;
  if (wantVideo) {
    videoConstraint = { width: { ideal: 640 }, height: { ideal: 360 }, frameRate: { ideal: 1, max: 5 } };
    if (state.config?.cameraDeviceId) {
      videoConstraint.deviceId = { ideal: state.config.cameraDeviceId };
    }
  }

  try {
    state.mediaStream = await navigator.mediaDevices.getUserMedia({ audio: audioConstraint, video: videoConstraint });
  } catch (err) {
    if (videoConstraint) {
      state.camEnabled = false;
      if (wantAudio) {
        try {
          state.mediaStream = await navigator.mediaDevices.getUserMedia({ audio: audioConstraint, video: false });
        } catch {
          state.mediaStream = await navigator.mediaDevices.getUserMedia({ audio: true, video: false });
        }
        showToolToast("Camera unavailable — running in Voice-Only mode");
      } else {
        state.mediaStream = new MediaStream();
        showToolToast("Camera unavailable and Microphone is blocked by Privacy Controls");
      }
    } else if (wantAudio) {
      // Fallback to unconstrained default microphone if a specific USB/BT headset rejects sampleRate/deviceId.
      state.mediaStream = await navigator.mediaDevices.getUserMedia({ audio: true, video: false });
    } else {
      state.mediaStream = new MediaStream();
    }
  }

  // Hot-unplug recovery: if the active microphone disappears mid-session, switch cleanly to default mic.
  for (const track of state.mediaStream.getAudioTracks()) {
    track.onended = () => {
      if (!state.shouldStayLive || state.config?.privacyPaused || state.config?.allowMicrophone === false) return;
      if (!state.mediaStream || !state.mediaStream.getAudioTracks().includes(track)) return;
      showToolToast("Microphone disconnected — switching to default mic...");
      refreshMediaDevices();
      if (state.isLive) {
        stopLiveSession().then(() => startLiveSession(true)).catch(() => {});
      }
    };
  }

  if (els.localVideo) {
    els.localVideo.srcObject = state.mediaStream.getVideoTracks().length > 0 ? state.mediaStream : null;
  }
  attachAudioAnalyser(state.mediaStream, "local");
  applyEffectiveMicState();
  refreshMediaDevices();
  return state.mediaStream;
}

function attachAudioAnalyser(stream, which) {
  try {
    if (!stream || stream.getAudioTracks().length === 0) {
      if (which === "local") state.localAnalyser = null;
      return;
    }
    if (!state.audioCtx) {
      state.audioCtx = new (window.AudioContext || window.webkitAudioContext)();
    }
    if (state.audioCtx.state === "suspended") state.audioCtx.resume().catch(() => {});
    const src = state.audioCtx.createMediaStreamSource(stream);
    const analyser = state.audioCtx.createAnalyser();
    analyser.fftSize = 256;
    analyser.smoothingTimeConstant = 0.65;
    src.connect(analyser);
    if (which === "remote") {
      state.remoteAnalyser = analyser;
      state.remoteBuf = new Uint8Array(analyser.frequencyBinCount);
    } else {
      state.localAnalyser = analyser;
      state.localBuf = new Uint8Array(analyser.frequencyBinCount);
    }
  } catch {}
}

// =========================================================================
// Windows WASAPI System Audio Loopback Mixer (Hear YouTube, Lectures & Calls)
// =========================================================================
function stopSystemAudioLoop() {
  if (state.sysAudioAbort) {
    try { state.sysAudioAbort.abort(); } catch {}
    state.sysAudioAbort = null;
  }
  state.mixNextPlayTime = 0;
}

function startSystemAudioLoop() {
  stopSystemAudioLoop();
  if (!state.sysAudioEnabled || !state.audioCtx || !state.mixDest) return;

  const ctrl = new AbortController();
  state.sysAudioAbort = ctrl;
  const ctxAudio = state.audioCtx;
  const gainNode = ctxAudio.createGain();
  gainNode.gain.value = 0.85;
  gainNode.connect(state.mixDest);

  (async () => {
    try {
      const res = await fetch("/api/desktop/system-audio", {
        signal: ctrl.signal,
        headers: SESSION_TOKEN ? { "X-Lavisto-Token": SESSION_TOKEN } : {},
      });
      if (!res.ok || !res.body) return;
      const reader = res.body.getReader();
      let leftover = null;

      while (!ctrl.signal.aborted) {
        const { value, done } = await reader.read();
        if (done) break;
        if (!value || value.byteLength === 0) continue;

        let bytes = value;
        if (leftover) {
          const merged = new Uint8Array(leftover.byteLength + value.byteLength);
          merged.set(leftover, 0);
          merged.set(value, leftover.byteLength);
          bytes = merged;
          leftover = null;
        }
        if (bytes.byteLength % 2 !== 0) {
          leftover = bytes.slice(bytes.byteLength - 1);
          bytes = bytes.subarray(0, bytes.byteLength - 1);
        }
        const sampleCount = bytes.byteLength / 2;
        if (sampleCount <= 0) continue;

        const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
        const audioBuf = ctxAudio.createBuffer(1, sampleCount, 16000);
        const chan = audioBuf.getChannelData(0);
        for (let i = 0; i < sampleCount; i++) {
          chan[i] = view.getInt16(i * 2, true) / 32768;
        }

        const now = ctxAudio.currentTime;
        if (state.mixNextPlayTime < now + 0.015 || state.mixNextPlayTime > now + 0.4) {
          state.mixNextPlayTime = now + 0.04;
        }
        const src = ctxAudio.createBufferSource();
        src.buffer = audioBuf;
        src.connect(gainNode);
        src.start(state.mixNextPlayTime);
        state.mixNextPlayTime += audioBuf.duration;
      }
    } catch {}
  })();
}

function buildOutboundMediaStream(rawStream) {
  stopSystemAudioLoop();
  if (!state.sysAudioEnabled) return rawStream;
  try {
    if (!state.audioCtx) {
      state.audioCtx = new (window.AudioContext || window.webkitAudioContext)();
    }
    if (state.audioCtx.state === "suspended") state.audioCtx.resume().catch(() => {});
    const dest = state.audioCtx.createMediaStreamDestination();
    state.mixDest = dest;
    if (rawStream.getAudioTracks().length > 0) {
      const micSrc = state.audioCtx.createMediaStreamSource(new MediaStream(rawStream.getAudioTracks()));
      micSrc.connect(dest);
    }
    startSystemAudioLoop();
    return new MediaStream([...dest.stream.getAudioTracks(), ...rawStream.getVideoTracks()]);
  } catch {
    return rawStream;
  }
}

// =========================================================================
// Continuous Screen Watch Loop (Stage 4: DataChannel-Safe + Change Dedup)
// =========================================================================
function syncScreenWatchLoop() {
  clearInterval(state.screenWatchTimer);
  state.screenWatchTimer = null;
  updateMediaButtons();

  if (!state.screenWatch || !state.isLive || !state.session) return;

  let lastFrameHash = "";
  let lastPushedAt = 0;
  let inFlight = false;

  const pushFrame = async () => {
    if (inFlight || !state.screenWatch || !state.isLive || !state.session) return;
    if (state.config?.privacyPaused || state.sensitiveActive) return;
    inFlight = true;
    try {
      // Force a periodic refresh every 15s even if static; otherwise skip identical frames to cut latency & bandwidth.
      const useHash = (Date.now() - lastPushedAt) < 15000 ? lastFrameHash : "";
      const url = useHash
        ? `/api/desktop/screenshot?mode=live&lastHash=${encodeURIComponent(useHash)}`
        : "/api/desktop/screenshot?mode=live";
      const shot = await api(url);
      if (shot.unchanged) return;
      if (shot.hash) lastFrameHash = shot.hash;
      if (shot.data && state.session) {
        lastPushedAt = Date.now();
        await state.session.send({
          event_type: "input.video.append",
          data: shot.data,
          mime_type: "image/jpeg",
        });
      }
    } catch {} finally {
      inFlight = false;
    }
  };
  pushFrame();
  state.screenWatchTimer = setInterval(pushFrame, 2500);
}

// =========================================================================
// Native Desktop Agent Tools + Living Memory + Reminders + Notes
// =========================================================================
async function loadMemoryUI() {
  try {
    const data = await api("/api/memory");
    const items = data.items || [];
    els.memoryCount.textContent = `${items.length} saved`;
    els.memoryList.innerHTML = "";
    if (!items.length) {
      els.memoryList.innerHTML = `<div class="empty-state">No memories yet — tell Lavisto anything to remember!</div>`;
      return;
    }
    for (const m of items.slice().reverse()) {
      const card = document.createElement("div");
      card.className = "list-card";
      card.innerHTML = `<div class="list-card-body"><div class="list-card-title"></div><div class="list-card-sub"></div></div><button class="del-btn" type="button" title="Forget">&times;</button>`;
      card.querySelector(".list-card-title").textContent = m.fact;
      card.querySelector(".list-card-sub").textContent = `${m.category} · ${m.createdAt}`;
      card.querySelector(".del-btn").addEventListener("click", async () => {
        await api("/api/memory", { method: "DELETE", body: JSON.stringify({ id: m.id }) }).catch(() => {});
        loadMemoryUI();
      });
      els.memoryList.appendChild(card);
    }
  } catch {}
}

async function loadRemindersUI() {
  try {
    const data = await api("/api/reminders");
    state.reminders = data.items || [];
    els.reminderList.innerHTML = "";
    if (!state.reminders.length) {
      els.reminderList.innerHTML = `<div class="empty-state">No active timers or reminders.</div>`;
      els.badgeReminder.classList.add("hidden");
      return;
    }
    const next = state.reminders[0];
    const minsLeft = Math.max(0, Math.ceil((next.dueAtUnix * 1000 - Date.now()) / 60000));
    els.badgeReminder.textContent = `TIMER · ${minsLeft}m`;
    els.badgeReminder.classList.remove("hidden");

    for (const r of state.reminders) {
      const left = Math.max(0, Math.ceil((r.dueAtUnix * 1000 - Date.now()) / 60000));
      const card = document.createElement("div");
      card.className = "list-card";
      card.innerHTML = `<div class="list-card-body"><div class="list-card-title"></div><div class="list-card-sub"></div></div><button class="del-btn" type="button" title="Cancel">&times;</button>`;
      card.querySelector(".list-card-title").textContent = r.message;
      card.querySelector(".list-card-sub").textContent = left <= 1 ? "Due in < 1 min" : `In ${left} min`;
      card.querySelector(".del-btn").addEventListener("click", async () => {
        await api("/api/reminders", { method: "DELETE", body: JSON.stringify({ id: r.id }) }).catch(() => {});
        loadRemindersUI();
      });
      els.reminderList.appendChild(card);
    }
  } catch {}
}

async function loadNotesUI() {
  try {
    const data = await api("/api/notes");
    const items = data.items || [];
    els.notesList.innerHTML = "";
    if (!items.length) {
      els.notesList.innerHTML = `<div class="empty-state">Ask Lavisto to "save a note" anytime.</div>`;
      return;
    }
    for (const n of items.slice(0, 8)) {
      const card = document.createElement("div");
      card.className = "list-card";
      card.innerHTML = `<div class="list-card-body"><div class="list-card-title"></div><div class="list-card-sub"></div></div>`;
      card.querySelector(".list-card-title").textContent = n.title;
      card.querySelector(".list-card-sub").textContent = `${n.updatedAt} · ${n.preview}`;
      els.notesList.appendChild(card);
    }
  } catch {}
}

function playGentleChime() {
  try {
    const ac = state.audioCtx || new (window.AudioContext || window.webkitAudioContext)();
    const osc = ac.createOscillator();
    const g = ac.createGain();
    osc.type = "sine";
    osc.frequency.setValueAtTime(660, ac.currentTime);
    osc.frequency.exponentialRampToValueAtTime(880, ac.currentTime + 0.25);
    g.gain.setValueAtTime(0.08, ac.currentTime);
    g.gain.exponentialRampToValueAtTime(0.001, ac.currentTime + 0.55);
    osc.connect(g);
    g.connect(ac.destination);
    osc.start();
    osc.stop(ac.currentTime + 0.55);
  } catch {}
}

async function triggerMorningBriefing(payload) {
  playGentleChime();
  showToolToast("Starting your Daily Morning Voice Briefing...");
  if (!state.isLive || !state.session) {
    await startLiveSession();
  }
  const p = payload || (await api("/api/briefing/now", { method: "POST" }));
  const mems = (p.memories || []).length ? `Living Memories: ${p.memories.join(" | ")}. ` : "";
  const rems = (p.reminders || []).length ? `Active Reminders: ${p.reminders.join(" | ")}. ` : "No pending reminders. ";
  const notes = (p.notes || []).length ? `Recent Notes: ${p.notes.join(", ")}. ` : "";
  const prompt = `[DAILY MORNING BRIEFING — ${p.date || "Today"}, ${p.time || ""}]: Greet the user warmly and deliver a crisp, energizing 30-45 second spoken morning briefing. Requested topics (use google_search for fresh live facts if relevant): ${p.topics || "weather and top headlines"}. ${mems}${rems}${notes}End by asking how you can help them kick off their day.`;
  if (state.isLive && state.session) {
    await state.session.send({
      event_type: "input",
      content: [{ type: "text", text: prompt }],
      mode: "immediate",
    });
  } else if ("speechSynthesis" in window) {
    const u = new SpeechSynthesisUtterance(`Good morning! Here is your briefing for ${p.date || "today"}. ${rems}`);
    window.speechSynthesis.speak(u);
  }
}

async function pollDueReminders() {
  try {
    const data = await api("/api/reminders/due");
    const due = data.due || [];
    if (due.length) {
      loadRemindersUI();
      for (const rem of due) {
        playGentleChime();
        showToolToast(`Reminder: ${rem.message}`);
        if (state.isLive && state.session) {
          await state.session.send({
            event_type: "input",
            content: [{ type: "text", text: `[REMINDER DUE NOW]: Please speak this reminder aloud to the user warmly and concisely right now: "${rem.message}"` }],
            mode: "immediate",
          });
        } else if ("speechSynthesis" in window) {
          const u = new SpeechSynthesisUtterance(`Reminder: ${rem.message}`);
          window.speechSynthesis.speak(u);
        }
      }
    }
    if (state.config?.briefingEnabled) {
      const br = await api("/api/briefing/due");
      if (br && br.due) {
        await triggerMorningBriefing(br);
      }
    }
  } catch {}
}

function updateLearnUI(learnStatus) {
  const active = !!learnStatus?.active;
  const replaying = !!learnStatus?.replaying;
  state.learningActive = active;
  state.replayingActive = replaying;
  els.btnLearn.classList.toggle("active-glow", active);
  els.badgeLearning.classList.toggle("hidden", !active && !replaying);
  els.badgeLearning.style.cursor = replaying ? "pointer" : "";
  els.badgeLearning.title = replaying ? "Click to stop workflow replay immediately" : "";
  if (replaying) {
    els.badgeLearning.textContent = learnStatus.replayStatus || "REPLAYING · CLICK OR ESC TO STOP";
  } else if (active) {
    const appPart = learnStatus.targetApp ? ` (${learnStatus.targetApp})` : "";
    els.badgeLearning.textContent = `FOLLOWING STEPS · ${learnStatus.stepCount || 0}${appPart}`;
  }
  if (els.learnStepCounter) {
    els.learnStepCounter.textContent = active
      ? `Recording (${learnStatus.stepCount || 0} steps)`
      : (state.learningSaving ? "Analyzing steps..." : "Idle");
  }
  if (els.btnLearnStudio) {
    els.btnLearnStudio.textContent = active ? "Stop & Save Skill" : (state.learningSaving ? "Learning..." : "Start Following");
    els.btnLearnStudio.disabled = state.learningSaving;
  }
}

els.badgeLearning?.addEventListener("click", async () => {
  if (!state.replayingActive) return;
  try {
    await api("/api/workflows/stop-replay", { method: "POST" });
    state.replayingActive = false;
    els.badgeLearning.classList.add("hidden");
    showToolToast("Workflow replay stopped");
  } catch (err) {
    showError(err.message);
  }
});

async function loadWorkflowsUI() {
  try {
    const data = await api("/api/workflows");
    const items = data.items || [];
    els.workflowList.innerHTML = "";
    if (!items.length) {
      els.workflowList.innerHTML = `<div class="empty-state">No learned apps yet — open any app and tap Start Following!</div>`;
      return;
    }
    for (const wf of items.slice().reverse()) {
      const card = document.createElement("div");
      card.className = "list-card";
      const stepsPreview = (wf.steps || []).slice(0, 3).map((s, i) => `${i + 1}. ${s}`).join(" · ");
      card.innerHTML = `
        <div class="list-card-body">
          <div class="list-card-title"></div>
          <div class="list-card-sub"></div>
          <div class="chip-row" style="margin-top:6px;">
            <button class="chip-btn btn-wf-guide" type="button">Guide Me</button>
            <button class="chip-btn btn-wf-replay" type="button">Replay</button>
            <button class="chip-btn btn-wf-stop" type="button">Stop</button>
          </div>
        </div>
        <button class="del-btn" type="button" title="Forget workflow">&times;</button>
      `;
      card.querySelector(".list-card-title").textContent = `${wf.appName}: ${wf.title}`;
      card.querySelector(".list-card-sub").textContent = stepsPreview || wf.summary;
      card.querySelector(".btn-wf-guide").addEventListener("click", async () => {
        if (!state.isLive || !state.session) await startLiveSession();
        if (state.session) {
          await state.session.send({
            event_type: "input",
            content: [{ type: "text", text: `Please walk me step-by-step through my learned workflow "${wf.title}" for ${wf.appName}. Here are the steps you learned: ${(wf.steps || []).join(" | ")}` }],
            mode: "immediate",
          });
          showToolToast(`Guiding you through ${wf.title}`);
        }
      });
      card.querySelector(".btn-wf-replay").addEventListener("click", async () => {
        const ok = await requestActionConfirmation(
          `Replay Workflow "${wf.title}"?`,
          `Lavisto will execute up to ${(wf.actions || []).length} automated desktop steps in ${wf.appName || "your app"}.`,
          [
            "Automated clicks and shortcuts will run on your active Windows desktop.",
            "Press Ctrl+Shift+X, ESC, or the red Emergency Stop button anytime to halt immediately.",
          ],
          "Approve & Replay"
        );
        if (!ok) return;
        try {
          await api("/api/workflows/replay", { method: "POST", body: JSON.stringify({ id: wf.id, confirmed: true }) });
          showToolToast(`Replaying ${wf.title} — click Stop or press ESC anytime`);
        } catch (err) {
          showError(err.message);
        }
      });
      card.querySelector(".btn-wf-stop").addEventListener("click", async () => {
        try {
          await api("/api/workflows/stop-replay", { method: "POST" });
          showToolToast("Workflow replay stopped");
        } catch (err) {
          showError(err.message);
        }
      });
      card.querySelector(".del-btn").addEventListener("click", async () => {
        await api("/api/workflows", { method: "DELETE", body: JSON.stringify({ id: wf.id }) }).catch(() => {});
        loadWorkflowsUI();
      });
      els.workflowList.appendChild(card);
    }
  } catch {}
}

async function startLearningFlow(goalOverride) {
  const goal = (goalOverride ?? els.learnGoalInput?.value ?? "").trim();
  try {
    const res = await api("/api/learn/start", { method: "POST", body: JSON.stringify({ goal }) });
    updateLearnUI(res.status);
    showToolToast("Following your steps — switch to your app and click through!");
    return res.status;
  } catch (err) {
    showError(err.message);
    return null;
  }
}

async function stopLearningFlow(titleOverride) {
  const title = (titleOverride ?? els.learnGoalInput?.value ?? "").trim();
  state.learningSaving = true;
  updateLearnUI({ active: false });
  showToolToast("Analyzing your steps with Gemini Vision...");
  try {
    const res = await api("/api/learn/stop", { method: "POST", body: JSON.stringify({ title }) });
    state.learningSaving = false;
    updateLearnUI({ active: false });
    if (els.learnGoalInput) els.learnGoalInput.value = "";
    loadWorkflowsUI();
    showToolToast(`Learned "${res.workflow?.title}" (${res.workflow?.steps?.length || 0} steps)!`);
    // Sync newly learned skill straight into the active live session immediately!
    if (state.isLive && state.session && res.workflow) {
      const stepsStr = (res.workflow.steps || []).map((s, i) => `${i + 1}. ${s}`).join(" | ");
      state.session.send({
        event_type: "input",
        content: [{ type: "text", text: `[SYSTEM SKILL LEARNED]: You just learned a new workflow for ${res.workflow.appName} named "${res.workflow.title}" (ID: ${res.workflow.id}). Steps: ${stepsStr}. Briefly confirm to the user in one warm sentence that you learned it and can guide or help them anytime.` }],
        mode: "queue",
      }).catch(() => {});
    }
    return res.workflow;
  } catch (err) {
    state.learningSaving = false;
    updateLearnUI({ active: false });
    showError(err.message);
    return null;
  }
}

const COACHABLE_APPS = [
  { match: ["mspaint", "paint 3d", "paintstudio"], key: "mspaint", label: "Paint", isPaint: true },
  { match: ["photoshop"], key: "photoshop", label: "Photoshop", isPaint: true },
  { match: ["krita"], key: "krita", label: "Krita", isPaint: true },
  { match: ["gimp"], key: "gimp", label: "GIMP", isPaint: true },
  { match: ["paintdotnet", "paint.net"], key: "paintdotnet", label: "Paint.NET", isPaint: true },
  { match: ["illustrator"], key: "illustrator", label: "Illustrator", isPaint: true },
  { match: ["blender"], key: "blender", label: "Blender", isPaint: false },
  { match: ["figma"], key: "figma", label: "Figma", isPaint: false },
  { match: ["canva"], key: "canva", label: "Canva", isPaint: false },
  { match: ["excel"], key: "excel", label: "Excel", isPaint: false },
  { match: ["powerpnt", "powerpoint"], key: "powerpnt", label: "PowerPoint", isPaint: false },
  { match: ["winword", "microsoft word"], key: "winword", label: "Word", isPaint: false },
  { match: ["audacity"], key: "audacity", label: "Audacity", isPaint: false },
  { match: ["obs64", "obs32"], key: "obs", label: "OBS Studio", isPaint: false },
  { match: ["capcut"], key: "capcut", label: "CapCut", isPaint: false },
];

function detectCoachableApp(activeApp, activeWindow) {
  const appLow = (activeApp || "").toLowerCase();
  const winLow = (activeWindow || "").toLowerCase();
  if (!appLow && !winLow) return null;
  if (appLow.includes("lavisto")) return null;
  for (const item of COACHABLE_APPS) {
    if (item.match.some((m) => appLow.includes(m) || winLow.includes(m))) {
      return item;
    }
  }
  // Catch Windows 11 Paint window titles ending in "- Paint"
  if (winLow === "paint" || winLow.endsWith(" - paint") || winLow.endsWith("– paint")) {
    return COACHABLE_APPS[0];
  }
  return null;
}

async function triggerAppCoach(coachOverride) {
  const coach = coachOverride || state.activeCoachApp || { key: "mspaint", label: "Paint", isPaint: true };
  if (!state.isLive || !state.session) {
    await startLiveSession();
  }
  if (!state.session) return;
  if (coach.isPaint && !state.screenWatch) {
    state.screenWatch = true;
    syncScreenWatchLoop();
  } else {
    try {
      const shot = await api("/api/desktop/screenshot?mode=live");
      if (shot.data && state.session) {
        await state.session.send({ event_type: "input.video.append", data: shot.data, mime_type: "image/jpeg" });
      }
    } catch {}
  }
  const prompt = coach.isPaint
    ? `I just opened ${coach.label} and tapped Teach Me! Look at my screen and guide me step-by-step on how to paint. Ask what I want to paint (or offer 2 fun easy ideas like a sunset over mountains or a cute cat), use point_at_ui_element to spotlight Paint's brush/color/size tools as we go, and use draw_canvas_guide to project glowing click-through tracing lines right onto my Paint canvas so I can paint over them.`
    : `I just opened ${coach.label} and tapped Teach Me! Look at my screen and offer to guide me step-by-step on what I'm trying to do, using point_at_ui_element to highlight buttons or menus on screen.`;
  await state.session.send({
    event_type: "input",
    content: [{ type: "text", text: prompt }],
    mode: "immediate",
  });
  showToolToast(`${coach.label} Coach active — watching your screen!`);
}

// =========================================================================
// v2.6.0 Superpowers: Snip-to-Ask, Art Reference Card, Routines, Local Files,
// Smart Clipboard Action Pills & Webcam Posture / 20-20-20 Wellness Coach
// =========================================================================
async function triggerSnipToAsk(fromTool = false) {
  showToolToast("Drag a box anywhere on screen (ESC to cancel)...");
  try {
    const res = await api("/api/desktop/snip-region", { method: "POST" });
    if (!res.data) throw new Error("No region captured");
    if (!state.isLive || !state.session) {
      await startLiveSession();
    }
    if (state.session) {
      await state.session.send({
        event_type: "input.video.append",
        data: res.data,
        mime_type: "image/jpeg",
      });
      if (!fromTool) {
        await state.session.send({
          event_type: "input",
          content: [{
            type: "text",
            text: "[SCREEN SNIP CAPTURED]: I just dragged a box around this specific part of my screen! Look closely at the zoomed-in crop you just received and explain, answer, solve, or translate what's inside clearly and concisely.",
          }],
          mode: "immediate",
        });
      }
      showToolToast("Snip sent to Lavisto!");
    }
    return { ok: true, note: "Cropped screen region sent to your visual stream." };
  } catch (err) {
    const msg = err.message || "";
    if (msg.toLowerCase().includes("cancel") || msg.toLowerCase().includes("small")) {
      showToolToast("Snip cancelled");
    } else {
      showError(msg);
    }
    return { ok: false, error: msg };
  }
}
window.__lavistoGlobalSnipHotkey = () => {
  triggerSnipToAsk(false);
};

function rasterizeImageToDataUrl(srcDataUrl, mime = "image/png", size = 1024) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      const c = document.createElement("canvas");
      c.width = size;
      c.height = size;
      const g = c.getContext("2d");
      g.fillStyle = "#ffffff";
      g.fillRect(0, 0, size, size);
      const scale = Math.min(size / Math.max(1, img.width), size / Math.max(1, img.height));
      const dw = img.width * scale;
      const dh = img.height * scale;
      g.drawImage(img, (size - dw) * 0.5, (size - dh) * 0.5, dw, dh);
      resolve(c.toDataURL(mime, 0.9));
    };
    img.onerror = () => reject(new Error("Could not render generated artwork"));
    img.src = srcDataUrl;
  });
}

function showArtReference(art) {
  if (!art || !els.refImageCard) return;
  state.currentArt = art;
  const title = (art.prompt || "Art Reference").trim();
  if (els.refImageTitle) {
    els.refImageTitle.textContent = title.length > 26 ? title.slice(0, 24) + "…" : title;
  }
  if (els.refImageImg) {
    els.refImageImg.src = art.dataUrl || "";
  }
  els.refImageCard.classList.remove("hidden");
}

async function openCurrentArtInPaint(artOverride) {
  const art = artOverride || state.currentArt;
  if (!art) return;
  showToolToast("Opening reference artwork in Microsoft Paint...");
  try {
    if (art.mode === "vector_svg" && art.dataUrl) {
      const pngData = await rasterizeImageToDataUrl(art.dataUrl, "image/png", 1024);
      await api("/api/image/open-paint", { method: "POST", body: JSON.stringify({ pngData }) });
    } else {
      await api("/api/image/open-paint", { method: "POST", body: JSON.stringify({ filePath: art.filePath }) });
    }
    showToolToast("Opened in Microsoft Paint!");
  } catch (err) {
    showError(err.message);
  }
}

async function generateArtReference(prompt, openInPaint = false) {
  const p = String(prompt || "").trim();
  if (!p) return null;
  if (els.btnArtGenerate) {
    els.btnArtGenerate.disabled = true;
    els.btnArtGenerate.textContent = "Creating...";
  }
  showToolToast(`Creating reference art: "${p.slice(0, 36)}"...`);
  try {
    const res = await api("/api/image/generate", {
      method: "POST",
      body: JSON.stringify({ prompt: p, openInPaint: openInPaint }),
    });
    const art = res.art;
    showArtReference(art);
    if (openInPaint && art?.mode === "vector_svg") {
      openCurrentArtInPaint(art).catch(() => {});
    }
    // Also share visual reference with Live session so Lavisto can coach from it!
    if (state.isLive && state.session && art?.dataUrl) {
      try {
        const jpegUrl = await rasterizeImageToDataUrl(art.dataUrl, "image/jpeg", 768);
        const b64 = jpegUrl.slice(jpegUrl.indexOf(",") + 1);
        await state.session.send({ event_type: "input.video.append", data: b64, mime_type: "image/jpeg" });
      } catch {}
    }
    showToolToast(`Reference saved to Pictures/Lavisto Art!`);
    return art;
  } catch (err) {
    showError(err.message);
    return null;
  } finally {
    if (els.btnArtGenerate) {
      els.btnArtGenerate.disabled = false;
      els.btnArtGenerate.textContent = "Create";
    }
  }
}

async function loadRoutinesUI() {
  if (!els.routineList) return;
  try {
    const data = await api("/api/routines");
    const items = data.items || [];
    els.routineList.innerHTML = "";
    if (!items.length) {
      els.routineList.innerHTML = `<div class="empty-state">No desktop routines yet.</div>`;
      return;
    }
    for (const rt of items) {
      const card = document.createElement("div");
      card.className = "list-card";
      card.innerHTML = `
        <div class="list-card-body">
          <div class="list-card-title"></div>
          <div class="list-card-sub"></div>
          <div class="chip-row" style="margin-top:5px;">
            <button class="chip-btn btn-rt-run" type="button">Run Now</button>
          </div>
        </div>
        ${rt.builtin ? "" : `<button class="del-btn" type="button" title="Delete routine">&times;</button>`}
      `;
      card.querySelector(".list-card-title").textContent = rt.name;
      card.querySelector(".list-card-sub").textContent = rt.description || "1-command desktop macro";
      card.querySelector(".btn-rt-run").addEventListener("click", () => {
        runRoutineByQuery(rt.id || rt.name, false).catch((err) => showError(err.message));
      });
      const del = card.querySelector(".del-btn");
      if (del) {
        del.addEventListener("click", async () => {
          await api("/api/routines", { method: "DELETE", body: JSON.stringify({ id: rt.id }) }).catch(() => {});
          loadRoutinesUI();
        });
      }
      els.routineList.appendChild(card);
    }
  } catch {}
}

async function runRoutineByQuery(query, fromTool = false) {
  const res = await api("/api/routines/run", { method: "POST", body: JSON.stringify({ name: query }) });
  const rt = res.routine || {};
  if (rt.windowMode) syncModeUI(rt.windowMode);
  if (rt.screenWatch && !state.screenWatch) {
    state.screenWatch = true;
    syncScreenWatchLoop();
  }
  if (rt.focusMinutes > 0) loadRemindersUI();
  showToolToast(`Ran ${rt.name || query}!`);
  if (!fromTool && rt.promptCue) {
    if (!state.isLive || !state.session) await startLiveSession();
    if (state.session) {
      await state.session.send({
        event_type: "input",
        content: [{ type: "text", text: `[ROUTINE ACTIVATED: ${rt.name}]: ${rt.promptCue}` }],
        mode: "immediate",
      }).catch(() => {});
    }
  }
  return res;
}

async function readLocalFileIntoLive(path, displayName, question = "", fromTool = false) {
  let confirmed = !fromTool;
  if (fromTool && state.config?.confirmAIActions !== false) {
    confirmed = await requestActionConfirmation(
      `Allow AI to Read "${displayName || path}"?`,
      "The AI requested reading a local file from your PC and sending its contents to Google Gemini.",
      [`File: ${path}`, "Only approve if you asked Lavisto to read this file (protects against prompt injection)."],
      "Approve & Read File"
    );
    if (!confirmed) {
      return { ok: false, cancelledByUser: true };
    }
  }
  showToolToast(`Reading ${displayName || path} with Gemini...`);
  const res = await api("/api/files/read", {
    method: "POST",
    body: JSON.stringify({ path, question, aiInitiated: fromTool, confirmed }),
  });
  loadSentLogUI();
  const info = res.result || {};
  state.droppedFile = info;
  const shortName = (displayName || info.filename || "file");
  if (els.badgeDroppedFile) {
    els.badgeDroppedFile.textContent = `FILE · ${shortName.length > 20 ? shortName.slice(0, 18) + "…" : shortName} ×`;
    els.badgeDroppedFile.classList.remove("hidden");
  }
  if (!fromTool) {
    if (!state.isLive || !state.session) await startLiveSession();
    if (state.session) {
      const kp = (info.keyPoints || []).map((k, i) => `${i + 1}. ${k}`).join(" | ");
      const cue = `[LOCAL FILE READ: "${shortName}"]: Summary: ${info.summary || ""}. Key Points: ${kp}. Details: ${info.context || ""}. Summarize this file warmly in 2-3 short spoken sentences and offer to answer questions about it.`;
      await state.session.send({
        event_type: "input",
        content: [{ type: "text", text: cue }],
        mode: "immediate",
      });
    }
  }
  showToolToast(`Loaded ${shortName}!`);
  return res;
}

async function searchLocalFilesUI(query = "") {
  if (!els.fileSearchList) return;
  try {
    const qParam = query ? `?q=${encodeURIComponent(query)}` : "";
    const data = await api(`/api/files/search${qParam}`);
    const items = data.items || [];
    els.fileSearchList.innerHTML = "";
    if (!items.length) {
      els.fileSearchList.innerHTML = `<div class="empty-state">No matching files found in Documents, Downloads, or Desktop.</div>`;
      return;
    }
    for (const f of items.slice(0, 8)) {
      const card = document.createElement("div");
      card.className = "list-card";
      card.innerHTML = `
        <div class="list-card-body">
          <div class="list-card-title"></div>
          <div class="list-card-sub"></div>
          <div class="chip-row" style="margin-top:5px;">
            <button class="chip-btn btn-file-ask" type="button">Ask Lavisto</button>
            <button class="chip-btn btn-file-open" type="button">Open</button>
          </div>
        </div>
      `;
      card.querySelector(".list-card-title").textContent = f.name;
      card.querySelector(".list-card-sub").textContent = `${f.folder} · ${f.sizeKB} KB · ${f.modifiedAt}`;
      card.querySelector(".btn-file-ask").addEventListener("click", () => {
        readLocalFileIntoLive(f.path, f.name, "", false).catch((err) => showError(err.message));
      });
      card.querySelector(".btn-file-open").addEventListener("click", () => {
        api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target: f.path }) }).catch((err) => showError(err.message));
      });
      els.fileSearchList.appendChild(card);
    }
  } catch (err) {
    showError(err.message);
  }
}

function showSmartClipboardBar(preview) {
  if (!els.clipboardPillBar || !preview) return;
  if (els.clipPreviewText) {
    els.clipPreviewText.textContent = `Copied: "${preview}"`;
  }
  els.clipboardPillBar.classList.remove("hidden");
  clearTimeout(state.clipHideTimer);
  state.clipHideTimer = setTimeout(() => {
    els.clipboardPillBar?.classList.add("hidden");
  }, 18000);
}

async function handleClipboardAction(action) {
  els.clipboardPillBar?.classList.add("hidden");
  clearTimeout(state.clipHideTimer);
  try {
    const clip = await api("/api/desktop/clipboard");
    const text = (clip.text || "").trim();
    if (!text) {
      showToolToast("Clipboard is empty");
      return;
    }
    if (!state.isLive || !state.session) await startLiveSession();
    if (!state.session) return;

    const targetLang = state.config?.translateTargetLang || "my preferred language";
    const prompts = {
      translate: `[SMART CLIPBOARD — TRANSLATE]: Translate the text I just copied into ${targetLang} clearly and naturally, and offer to copy the translation back to my clipboard:\n\n${text.slice(0, 3500)}`,
      summarize: `[SMART CLIPBOARD — SUMMARIZE]: Give me a crisp 2-3 sentence spoken summary of the text I just copied:\n\n${text.slice(0, 3500)}`,
      reply: `[SMART CLIPBOARD — DRAFT REPLY]: Draft a polite, natural, ready-to-send reply to the message I just copied, read it aloud briefly, and copy the reply to my clipboard using copy_to_clipboard:\n\n${text.slice(0, 3500)}`,
      explain: `[SMART CLIPBOARD — EXPLAIN]: Explain the text or code I just copied in simple, clear terms:\n\n${text.slice(0, 3500)}`,
    };
    showToolToast(`Clipboard: ${action}...`);
    await state.session.send({
      event_type: "input",
      content: [{ type: "text", text: prompts[action] || prompts.explain }],
      mode: "immediate",
    });
  } catch (err) {
    showError(err.message);
  }
}

async function triggerWellnessCheck(manual = false) {
  if (!manual && (!state.isLive || !state.session || state.meetingMuted)) return;
  if (manual && (!state.isLive || !state.session)) {
    await startLiveSession();
  }
  if (!state.session) return;
  showToolToast("Checking posture & 20-20-20 eye rest...");
  await state.session.send({
    event_type: "input",
    content: [{
      type: "text",
      text: "[WELLNESS & POSTURE CHECK]: Look at me gently through the live webcam right now! In 1-2 warm, caring sentences, give me a quick posture check (shoulders/neck/head position), invite me to take a sip of water, and remind me of the 20-20-20 eye-strain rule (look 20 feet away for 20 seconds).",
    }],
    mode: manual ? "immediate" : "queue",
  }).catch(() => {});
}

function syncWellnessTimer() {
  clearInterval(state.wellnessTimer);
  state.wellnessTimer = null;
  if (!state.config?.wellnessCoach) return;
  const mins = Math.max(5, Number(state.config.wellnessIntervalMin || 20));
  state.wellnessTimer = setInterval(() => {
    triggerWellnessCheck(false);
  }, mins * 60000);
}

// =========================================================================
// P0 Privacy Kill-Switch & Sensor Controls + P2 Usage & Subscription UI
// =========================================================================
function releaseAllHardwareMedia() {
  stopSystemAudioLoop();
  if (state.mediaStream) {
    for (const t of state.mediaStream.getTracks()) {
      try { t.stop(); } catch {}
    }
    state.mediaStream = null;
  }
  state.localAnalyser = null;
  state.remoteAnalyser = null;
  if (els.localVideo) {
    els.localVideo.srcObject = null;
  }
  updateMediaButtons();
}

let pendingConsentResolve = null;

function requestExplicitConsent(kind) {
  const specs = {
    screen: {
      title: "Consent to Continuous Screen Monitoring",
      subtitle: "Before Lavisto continuously watches your screen, please confirm:",
      bullets: [
        "Lavisto will periodically capture screenshots while your Live session is active.",
        "Password managers, banking windows, and private browsers are automatically masked.",
        "A visible SCREEN WATCHING indicator stays lit whenever capture is active.",
        "You can pause immediately anytime via Privacy Pause (Ctrl+Shift+P) or the Screen button.",
      ],
      acceptLabel: "I Consent — Start Screen Watch",
    },
    clipboard: {
      title: "Consent to Clipboard Monitoring",
      subtitle: "Before Lavisto monitors text you copy to show Smart Clipboard pills, please confirm:",
      bullets: [
        "Lavisto checks copied text locally to offer Translate, Summarize, Reply, and Explain pills.",
        "Password managers, 2FA/banking pages, and private browser windows are automatically excluded.",
        "You can turn off or revoke clipboard monitoring consent anytime in Privacy & Permissions.",
      ],
      acceptLabel: "I Consent — Enable Clipboard Monitoring",
    },
    automation: {
      title: "Grant Desktop Automation Permission",
      subtitle: "Desktop automation allows Lavisto to interact with Windows apps on your behalf:",
      bullets: [
        "Permits AI-guided mouse clicks, keyboard typing, Paint demo strokes, and learned workflow replay.",
        "Remains OFF by default until you explicitly approve it.",
        "Press Ctrl+Shift+X, ESC, or the red Emergency Stop button anytime to halt automation immediately.",
      ],
      acceptLabel: "I Consent — Allow Desktop Automation",
    },
  };
  const spec = specs[kind];
  if (!spec || !els.consentModal) return Promise.resolve(false);

  if (pendingConsentResolve) {
    pendingConsentResolve(false);
    pendingConsentResolve = null;
  }
  els.consentTitle.textContent = spec.title;
  els.consentSubtitle.textContent = spec.subtitle;
  els.consentBullets.innerHTML = "";
  for (const line of spec.bullets) {
    const li = document.createElement("li");
    li.textContent = line;
    els.consentBullets.appendChild(li);
  }
  els.btnConsentAccept.textContent = spec.acceptLabel;
  els.consentModal.classList.remove("hidden");

  return new Promise((resolve) => {
    pendingConsentResolve = resolve;
  });
}

function requestActionConfirmation(title, subtitle, bullets = [], acceptLabel = "Approve Once") {
  if (!els.consentModal) return Promise.resolve(false);
  if (pendingConsentResolve) {
    pendingConsentResolve(false);
    pendingConsentResolve = null;
  }
  els.consentTitle.textContent = title || "Confirm Action";
  els.consentSubtitle.textContent = subtitle || "Please confirm before Lavisto performs this desktop action:";
  els.consentBullets.innerHTML = "";
  for (const line of bullets) {
    const li = document.createElement("li");
    li.textContent = line;
    els.consentBullets.appendChild(li);
  }
  els.btnConsentAccept.textContent = acceptLabel;
  els.consentModal.classList.remove("hidden");
  return new Promise((resolve) => {
    pendingConsentResolve = resolve;
  });
}

async function loadAuditLogUI() {
  if (!els.auditLogList) return;
  try {
    const res = await api("/api/audit?limit=20");
    const entries = res.entries || [];
    els.auditLogList.innerHTML = "";
    if (!entries.length) {
      els.auditLogList.innerHTML = `<div class="tiny muted">No automation or security events recorded yet.</div>`;
      return;
    }
    for (const ev of entries) {
      const row = document.createElement("div");
      row.className = "audit-row";
      const left = document.createElement("span");
      const timePart = (ev.timestamp || "").slice(11, 19);
      left.textContent = `${timePart} · ${ev.action}${ev.target ? " (" + ev.target + ")" : ""}`;
      const right = document.createElement("span");
      right.className = `audit-outcome-${ev.outcome || "allowed"}`;
      right.textContent = (ev.outcome || "").toUpperCase();
      row.append(left, right);
      els.auditLogList.appendChild(row);
    }
  } catch {}
}

els.btnRefreshAudit?.addEventListener("click", () => loadAuditLogUI());

els.btnConsentAccept?.addEventListener("click", () => {
  els.consentModal?.classList.add("hidden");
  const r = pendingConsentResolve;
  pendingConsentResolve = null;
  if (r) r(true);
});

els.btnConsentCancel?.addEventListener("click", () => {
  els.consentModal?.classList.add("hidden");
  const r = pendingConsentResolve;
  pendingConsentResolve = null;
  if (r) r(false);
});

function updatePrivacyUI() {
  const cfg = state.config || {};
  const paused = !!cfg.privacyPaused;
  els.btnPrivacyPause?.classList.toggle("privacy-on", paused);
  if (els.privacyStatusPill) {
    if (paused) {
      els.privacyStatusPill.textContent = "Privacy Paused (All Sensors Off)";
      els.privacyStatusPill.style.color = "#fca5a5";
    } else if (state.emergencyStopped) {
      els.privacyStatusPill.textContent = "Emergency Stop Active (Automation Halted)";
      els.privacyStatusPill.style.color = "#fca5a5";
    } else if (state.sensitiveActive) {
      els.privacyStatusPill.textContent = `Masked · ${state.sensitiveApp}`;
      els.privacyStatusPill.style.color = "#fcd34d";
    } else {
      els.privacyStatusPill.textContent = "Sensors Active";
      els.privacyStatusPill.style.color = "#6ee7b7";
    }
  }
  if (els.btnPrivacyStudio) {
    els.btnPrivacyStudio.textContent = paused
      ? "Resume Sensors (Ctrl+Shift+P)"
      : "Pause All Sensors (Ctrl+Shift+P)";
  }
  if (els.screenConsentHint) {
    els.screenConsentHint.textContent = cfg.screenMonitorConsent
      ? "Continuous screen monitoring consent granted (click Revoke below to clear)"
      : "Continuous screen monitoring requires explicit consent";
  }
  if (els.clipboardConsentHint) {
    els.clipboardConsentHint.textContent = cfg.clipboardMonitorConsent
      ? "Clipboard monitoring consent granted (auto-masked on sensitive windows)"
      : "Clipboard monitoring is OFF until you grant explicit consent";
  }
  if (els.automationConsentHint) {
    els.automationConsentHint.textContent = cfg.allowUIControl && cfg.automationConsent && !state.emergencyStopped
      ? "ENABLED · Clicks, typing & replay permitted — Ctrl+Shift+X or ESC stops immediately"
      : "OFF by default · Requires explicit consent · Ctrl+Shift+X / ESC stops anytime";
  }
  if (els.toggleUiControl) els.toggleUiControl.checked = !!(cfg.allowUIControl && cfg.automationConsent);
  if (els.toggleUiControlPrivacy) els.toggleUiControlPrivacy.checked = !!(cfg.allowUIControl && cfg.automationConsent);
  if (els.toggleSmartClipboard) els.toggleSmartClipboard.checked = !!(cfg.smartClipboard && cfg.clipboardMonitorConsent);
  if (els.badgePrivacy) {
    if (paused) {
      els.badgePrivacy.textContent = "PRIVACY PAUSED · SENSORS OFF";
      els.badgePrivacy.classList.remove("hidden");
    } else if (state.sensitiveActive) {
      els.badgePrivacy.textContent = `AUTO-MASKED · ${(state.sensitiveApp || "SENSITIVE").toUpperCase()}`;
      els.badgePrivacy.classList.remove("hidden");
    } else {
      els.badgePrivacy.classList.add("hidden");
    }
  }
  updateSensorActivityIndicators();
}

async function triggerEmergencyStop() {
  try {
    const res = await api("/api/automation/emergency-stop", { method: "POST" });
    if (res.config) state.config = res.config;
    state.automationActive = false;
    state.emergencyStopped = true;
    state.learningActive = false;
    els.badgeClearGuide?.classList.add("hidden");
    updatePrivacyUI();
    updateMediaButtons();
    showToolToast("EMERGENCY STOP — All desktop automation halted & UI Control turned OFF");
  } catch (err) {
    showError("Emergency stop error: " + err.message);
  }
}
window.__lavistoGlobalEmergencyStop = () => {
  triggerEmergencyStop();
};

async function setPrivacyPaused(paused) {
  const next = !!paused;
  try {
    const res = await api("/api/privacy", { method: "POST", body: JSON.stringify({ privacyPaused: next }) });
    if (res.config) state.config = res.config;
    if (next) {
      state.screenWatch = false;
      state.screenCaptureActive = false;
      state.automationActive = false;
      els.clipboardPillBar?.classList.add("hidden");
      await stopLiveSession();
      releaseAllHardwareMedia();
      setStatus("idle", "Privacy Paused");
      showToolToast("Privacy Pause ON — Camera LED, Mic, Screen, Clipboard & Automation OFF");
    } else {
      showToolToast("Privacy Pause OFF — tap Go Live anytime");
    }
    updatePrivacyUI();
    updateMediaButtons();
  } catch (err) {
    showError(err.message);
  }
}
window.__lavistoGlobalPrivacyHotkey = () => {
  setPrivacyPaused(!state.config?.privacyPaused);
};

async function loadUsageUI() {
  try {
    const res = await api("/api/usage");
    const u = res.usage;
    if (!u) return;
    if (els.planBadge) {
      els.planBadge.textContent = u.plan?.displayName || "BYOK · Unlimited";
    }
    if (els.statLiveMins) {
      const m = Number(u.month?.liveMinutes || 0);
      els.statLiveMins.textContent = m >= 60 ? `${(m / 60).toFixed(1)}h` : `${Math.round(m)}m`;
    }
    if (els.statAiHealth) {
      els.statAiHealth.textContent = `${Math.round(Number(u.aiSuccessRate ?? 100))}%`;
    }
    if (els.statEstCost) {
      els.statEstCost.textContent = `$${Number(u.month?.estimatedCostUsd || 0).toFixed(2)}`;
    }
    if (els.quotaStatusLine) {
      const q = u.quota || {};
      const active30 = Number(u.activeDaysLast30 || 0);
      if (q.liveMinutesCap > 0) {
        const liveUsed = Math.round(Number(q.liveMinutesUsed || 0));
        const artCapText = q.artCap > 0 ? ` · ${q.artUsed || 0}/${q.artCap} art` : "";
        els.quotaStatusLine.textContent = `Quota: ${liveUsed}/${q.liveMinutesCap}m live${artCapText} · ${active30} active day${active30 === 1 ? "" : "s"} (30d)`;
      } else {
        els.quotaStatusLine.textContent = `Unlimited monthly usage · ${active30} active day${active30 === 1 ? "" : "s"} (30d)`;
      }
    }
    if (els.accountMetaLine) {
      const acct = u.account || {};
      const parts = [];
      if (acct.email) parts.push(acct.email);
      if (acct.maskedLicenseKey) parts.push(acct.maskedLicenseKey);
      if (acct.expiresAt) parts.push(`exp ${acct.expiresAt}`);
      parts.push(`${(acct.updateChannel || "stable").toUpperCase()} channel`);
      els.accountMetaLine.textContent = parts.join(" · ");
    }
    if (els.licenseEmailInput && !els.licenseEmailInput.matches(":focus") && u.account?.email) {
      els.licenseEmailInput.value = u.account.email;
    }
    if (els.selectUpdateChannel && u.account?.updateChannel) {
      els.selectUpdateChannel.value = u.account.updateChannel;
    }
  } catch {}
}

async function exportUsageFile(format = "csv") {
  try {
    const res = await fetch(`/api/usage/export?format=${encodeURIComponent(format)}`, {
      headers: SESSION_TOKEN ? { "X-Lavisto-Token": SESSION_TOKEN } : {},
    });
    if (!res.ok) throw new Error(`Export failed (${res.status})`);
    const text = await res.text();
    const blob = new Blob([text], { type: format === "csv" ? "text/csv" : "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = format === "csv" ? "lavisto-usage-metrics.csv" : "lavisto-usage-metrics.json";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    showToolToast(`Exported lavisto-usage-metrics.${format}`);
  } catch (err) {
    showError(err.message);
  }
}

async function pollDesktopStatus() {
  try {
    const st = await api("/api/desktop/status");

    // 0. Sync sensitive window auto-mask, live capture & automation indicators
    state.sensitiveActive = !!st.sensitiveActive;
    state.sensitiveApp = st.sensitiveApp || "";
    state.screenCaptureActive = !!st.screenCaptureActive;
    state.automationActive = !!st.automationActive;
    state.emergencyStopped = !!st.emergencyStopped;
    if (state.config && st.emergencyStopped && state.config.allowUIControl) {
      state.config.allowUIControl = false;
    }
    updatePrivacyUI();

    // 1. Update Follow-Me Learning & Replay status badges live
    if (st.learnStatus) {
      updateLearnUI(st.learnStatus);
    }

    // 1b. Smart Clipboard Action Pills (only when explicitly consented & enabled)
    if (st.clipboardChanged && st.clipboardPreview && state.config?.smartClipboard && state.config?.clipboardMonitorConsent && !state.config?.privacyPaused) {
      showSmartClipboardBar(st.clipboardPreview);
    }

    // 2. Show automatic badge when user opens an app Lavisto has learned before
    const matched = st.matchedWorkflows || [];
    if (matched.length > 0 && st.activeApp && !state.learningActive) {
      els.badgeKnownApp.textContent = `KNOWS ${st.activeApp.toUpperCase()} (${matched.length})`;
      els.badgeKnownApp.classList.remove("hidden");
    } else {
      els.badgeKnownApp.classList.add("hidden");
    }

    // 2b. Auto App & Paint Coach detection
    const coach = detectCoachableApp(st.activeApp, st.activeWindow);
    state.activeCoachApp = coach;
    if (coach && !state.learningActive) {
      els.badgeCoachApp.textContent = coach.isPaint
        ? `PAINT COACH · ${coach.label.toUpperCase()}`
        : `TEACH ME · ${coach.label.toUpperCase()}`;
      els.badgeCoachApp.classList.remove("hidden");

      if (
        state.config?.autoAppCoach !== false &&
        state.isLive &&
        state.session &&
        !state.coachedApps.has(coach.key)
      ) {
        state.coachedApps.add(coach.key);
        const cue = coach.isPaint
          ? `[APP OPENED: ${coach.label}]: The user just opened ${coach.label} on their Windows desktop! Warmly greet them in 1-2 short, upbeat sentences and offer to teach them how to paint step-by-step right now — mention you can spotlight Paint's brushes and colors and project glowing tracing guide lines directly onto their Paint canvas for whatever they want to paint.`
          : `[APP OPENED: ${coach.label}]: The user just opened ${coach.label}. In one brief friendly sentence, let them know you noticed ${coach.label} is open and can guide them step-by-step on screen whenever they want.`;
        state.session.send({
          event_type: "input",
          content: [{ type: "text", text: cue }],
          mode: "queue",
        }).catch(() => {});
      }
    } else {
      els.badgeCoachApp.classList.add("hidden");
    }

    // 3. Auto-mute in meetings
    if (!state.config?.autoMuteMeetings) {
      if (state.meetingMuted) {
        state.meetingMuted = false;
        state.meetingApp = "";
        applyEffectiveMicState();
      }
      return;
    }
    const was = state.meetingMuted;
    state.meetingMuted = !!st.inMeeting;
    state.meetingApp = st.meetingApp || "";
    if (was !== state.meetingMuted) {
      applyEffectiveMicState();
      showToolToast(state.meetingMuted ? `Auto-muted for ${state.meetingApp}` : "Meeting ended — Lavisto mic resumed");
    }
  } catch {}
}

function withToolTimeout(promise, ms, label) {
  let timer = null;
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error(`${label} timed out after ${Math.round(ms / 1000)}s`)), ms);
  });
  return Promise.race([promise, timeout]).finally(() => {
    if (timer) clearTimeout(timer);
  });
}

async function handleFunctionCall(ev) {
  const { call_id, name, arguments: args } = ev;
  if (call_id) {
    if (state.recentToolCallIds.has(call_id)) {
      return; // Idempotency guard: ignore duplicate delivery of the same tool call
    }
    state.recentToolCallIds.add(call_id);
    if (state.recentToolCallIds.size > 60) {
      const oldest = state.recentToolCallIds.values().next().value;
      state.recentToolCallIds.delete(oldest);
    }
  }
  const toolTimeoutMs = (name === "generate_reference_image" || name === "read_local_file" || name === "draw_canvas_guide") ? 45_000 : 25_000;
  let result = {};
  let isError = false;

  try {
    await withToolTimeout((async () => {
    if (name === "get_active_window") {
      showToolToast("Checking your active Windows app...");
      const data = await api("/api/desktop/status");
      if (data.sensitiveActive) {
        result = { active_window_title: "[Private Window]", active_app: "Private App", privacy_masked: true };
      } else {
        state.lastActiveApp = data.activeApp || "";
        result = { active_window_title: data.activeWindow || "Windows Desktop", active_app: data.activeApp || "" };
      }
    } else if (name === "capture_desktop_screen") {
      let confirmed = state.config?.confirmAIActions === false;
      if (!confirmed) {
        confirmed = await requestActionConfirmation(
          "Allow AI to Capture Your Screen?",
          "The AI requested taking a desktop screenshot to send to Google Gemini (visible private windows will be blurred automatically).",
          ["Only approve if you asked Lavisto to look at your screen."],
          "Approve Screenshot"
        );
      }
      if (!confirmed) {
        result = { ok: false, cancelledByUser: true };
      } else {
        showToolToast("Looking at your Windows screen...");
        const shot = await api("/api/desktop/screenshot?mode=live&aiInitiated=1&confirmed=1&source=ai_tool");
        if (state.session && shot.data) {
          await state.session.send({ event_type: "input.video.append", data: shot.data, mime_type: "image/jpeg" });
        }
        loadSentLogUI();
        const blurredCount = Array.isArray(shot.redactedWindows) ? shot.redactedWindows.length : 0;
        result = {
          ok: true,
          blurredPrivateWindows: blurredCount,
          note: blurredCount > 0
            ? `Fresh desktop screenshot sent (${blurredCount} private window(s) automatically blurred).`
            : "Fresh desktop screenshot sent to your visual stream.",
        };
      }
    } else if (name === "read_clipboard") {
      let confirmed = state.config?.confirmAIActions === false;
      if (!confirmed) {
        confirmed = await requestActionConfirmation(
          "Allow AI to Read Your Clipboard?",
          "The AI requested reading your Windows clipboard text (passwords and secrets are automatically blocked).",
          ["Only approve if you intentionally copied text for Lavisto to inspect."],
          "Approve Clipboard Read"
        );
      }
      if (!confirmed) {
        result = { ok: false, cancelledByUser: true };
      } else {
        showToolToast("Reading your Windows clipboard...");
        const clip = await api("/api/desktop/clipboard?aiInitiated=1&confirmed=1");
        loadSentLogUI();
        result = { ok: true, text: clip.text || "(clipboard is empty)" };
      }
    } else if (name === "copy_to_clipboard") {
      const text = args?.text || "";
      showToolToast("Copied to Windows clipboard");
      await api("/api/desktop/clipboard", { method: "POST", body: JSON.stringify({ text }) });
      result = { ok: true, copied_length: text.length };
    } else if (name === "open_url_or_app") {
      const target = args?.target || "";
      try {
        showToolToast(`Opening ${target}...`);
        await api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target, aiInitiated: true }) });
        result = { ok: true, opened: target };
      } catch (openErr) {
        if (String(openErr.message || "").toLowerCase().includes("confirmation")) {
          const isURL = /^https?:\/\//i.test(target);
          const ok = await requestActionConfirmation(
            isURL ? "Allow AI to Open External Link?" : `Launch Custom App "${target}"?`,
            isURL
              ? "The AI requested opening an external website in your browser. Verify the destination before approving."
              : "Lavisto requested launching a custom-approved application on your desktop.",
            [`Target: ${target}`, "Only approve if you requested opening this link or app (blocks prompt-injection leaks)."],
            isURL ? "Approve & Open Link" : "Approve & Launch"
          );
          if (!ok) {
            result = { ok: false, cancelledByUser: true };
          } else {
            await api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target, aiInitiated: true, confirmed: true }) });
            result = { ok: true, opened: target };
          }
        } else {
          throw openErr;
        }
      }
    } else if (name === "media_control") {
      const action = args?.action || "";
      showToolToast(`Media: ${action.replace("_", " ")}`);
      await api("/api/desktop/media", { method: "POST", body: JSON.stringify({ action }) });
      result = { ok: true, action };
    } else if (name === "windows_system_control") {
      const action = args?.action || "";
      const needsConfirm = action === "lock_screen" || action === "open_windows_update";
      let confirmed = false;
      if (needsConfirm) {
        confirmed = await requestActionConfirmation(
          `Confirm Windows Action: ${action.replaceAll("_", " ")}`,
          "This system action changes your Windows session state.",
          [`Requested action: ${action}`, "Approve only if you intentionally asked Lavisto to do this."],
          "Approve Action"
        );
        if (!confirmed) {
          result = { ok: false, cancelledByUser: true };
        }
      }
      if (!needsConfirm || confirmed) {
        showToolToast(`Windows: ${action.replaceAll("_", " ")}`);
        await api("/api/desktop/system", { method: "POST", body: JSON.stringify({ action, confirmed }) });
        result = { ok: true, action };
      }
    } else if (name === "remember_fact") {
      const fact = args?.fact || "";
      const category = args?.category || "general";
      showToolToast("Saved to Living Memory");
      const res = await api("/api/memory", { method: "POST", body: JSON.stringify({ fact, category }) });
      loadMemoryUI();
      result = { ok: true, saved: res.item };
    } else if (name === "forget_fact") {
      const query = args?.query || "";
      showToolToast("Updated Living Memory");
      const res = await api("/api/memory", { method: "DELETE", body: JSON.stringify({ query }) });
      loadMemoryUI();
      result = { ok: true, removed_count: res.removed || 0 };
    } else if (name === "set_reminder") {
      const message = args?.message || "Reminder";
      const minutes = Number(args?.minutes || 5);
      showToolToast(`Reminder set for ${minutes} min`);
      const res = await api("/api/reminders", { method: "POST", body: JSON.stringify({ message, minutes }) });
      loadRemindersUI();
      result = { ok: true, reminder: res.item };
    } else if (name === "save_note") {
      const title = args?.title || "Voice Note";
      const content = args?.content || "";
      const category = args?.category || "note";
      showToolToast(`Saved note: ${title}`);
      const res = await api("/api/notes", { method: "POST", body: JSON.stringify({ title, content, category }) });
      loadNotesUI();
      result = { ok: true, saved_file: res.note?.filename };
    } else if (name === "start_learning_app") {
      const st = await startLearningFlow(args?.goal || "");
      result = { ok: !!st, status: st, note: "Now watching user's clicks, shortcuts, and app screens. Ask them to go ahead and show you their steps, and tell you when done." };
    } else if (name === "stop_learning_app") {
      const wf = await stopLearningFlow(args?.title || "");
      if (!wf) {
        isError = true;
        result = { error: "Could not save workflow (no steps recorded yet)." };
      } else {
        result = { ok: true, workflow: { id: wf.id, appName: wf.appName, title: wf.title, summary: wf.summary, steps: wf.steps } };
      }
    } else if (name === "list_learned_workflows") {
      const appFilter = args?.app_name ? `?app=${encodeURIComponent(args.app_name)}` : "";
      const res = await api(`/api/workflows${appFilter}`);
      result = { ok: true, workflows: res.items || [] };
    } else if (name === "replay_learned_workflow") {
      const wfId = args?.workflow_id || "";
      const ok = await requestActionConfirmation(
        "Confirm Automated Workflow Replay",
        "Lavisto wants to replay a learned workflow on your Windows desktop.",
        [
          `Workflow ID: ${wfId}`,
          "Press Ctrl+Shift+X, ESC, or the red Emergency Stop button anytime to stop immediately.",
        ],
        "Approve & Replay"
      );
      if (!ok) {
        result = { ok: false, cancelledByUser: true };
      } else {
        await api("/api/workflows/replay", { method: "POST", body: JSON.stringify({ id: wfId, confirmed: true }) });
        showToolToast("Replaying learned workflow (Ctrl+Shift+X / ESC to stop)");
        result = { ok: true, note: "Workflow replay started. Tell the user they can press Ctrl+Shift+X or ESC anytime to stop." };
      }
    } else if (name === "point_at_ui_element") {
      const desc = args?.description || "";
      showToolToast(`Highlighting: ${desc}`);
      const res = await api("/api/desktop/vision-point", { method: "POST", body: JSON.stringify({ description: desc }) });
      result = res;
    } else if (name === "click_ui_element") {
      const desc = args?.description || "";
      const dbl = !!args?.double_click;
      const ok = await requestActionConfirmation(
        `Confirm Automated ${dbl ? "Double-Click" : "Click"}`,
        `Lavisto wants to ${dbl ? "double-click" : "click"} a UI element on your screen:`,
        [`Target description: ${desc}`, "Press Ctrl+Shift+X or ESC anytime to halt automation."],
        "Approve Click"
      );
      if (!ok) {
        result = { ok: false, cancelledByUser: true };
      } else {
        showToolToast(`Clicking: ${desc}`);
        const res = await api("/api/desktop/vision-click", { method: "POST", body: JSON.stringify({ description: desc, doubleClick: dbl, confirmed: true }) });
        result = res;
      }
    } else if (name === "draw_canvas_guide") {
      const subject = args?.subject || "simple drawing";
      const durationSec = Number(args?.duration_sec || 90);
      showToolToast(`Projecting tracing guide: ${subject}...`);
      const res = await api("/api/desktop/canvas-guide", {
        method: "POST",
        body: JSON.stringify({ subject, durationSec }),
      });
      if (res.shapeCount > 0) {
        els.badgeClearGuide.classList.remove("hidden");
        showToolToast(`Tracing guide on canvas (${res.shapeCount} shapes) — paint right over it!`);
      }
      result = res;
    } else if (name === "clear_canvas_guide") {
      await api("/api/desktop/canvas-guide/clear", { method: "POST" });
      els.badgeClearGuide.classList.add("hidden");
      showToolToast("Tracing guide cleared");
      result = { ok: true };
    } else if (name === "paint_demo_stroke") {
      const points = Array.isArray(args?.points) ? args.points : [];
      const ok = await requestActionConfirmation(
        "Confirm Automated Brush Stroke",
        `Lavisto wants to drag a demo brush stroke (${points.length} points) on your canvas.`,
        ["Press Ctrl+Shift+X or ESC anytime to stop immediately."],
        "Approve Stroke"
      );
      if (!ok) {
        result = { ok: false, cancelledByUser: true };
      } else {
        showToolToast("Demonstrating brush stroke (Ctrl+Shift+X / ESC to stop)...");
        const res = await api("/api/desktop/canvas-stroke", {
          method: "POST",
          body: JSON.stringify({ points, confirmed: true }),
        });
        result = res;
      }
    } else if (name === "type_into_active_app") {
      const text = args?.text || "";
      const pressEnter = !!args?.press_enter;
      const ok = await requestActionConfirmation(
        "Confirm Automated Typing",
        `Lavisto wants to type ${text.length} characters${pressEnter ? " and press Enter" : ""} into your active app.`,
        [
          "Automated typing is blocked on password managers, banking apps, and command shells.",
          "Press Ctrl+Shift+X or ESC anytime to stop immediately.",
        ],
        "Approve Typing"
      );
      if (!ok) {
        result = { ok: false, cancelledByUser: true };
      } else {
        showToolToast("Voice typing into your active app (Ctrl+Shift+X / ESC to stop)...");
        const res = await api("/api/desktop/type", {
          method: "POST",
          body: JSON.stringify({ text, pressEnter, confirmed: true }),
        });
        result = res;
      }
    } else if (name === "trigger_daily_briefing") {
      showToolToast("Preparing your Daily Morning Briefing...");
      const res = await api("/api/briefing/now", { method: "POST" });
      result = res;
    } else if (name === "snip_region_to_ask") {
      result = await triggerSnipToAsk(true);
    } else if (name === "generate_reference_image") {
      const art = await generateArtReference(args?.prompt || "", !!args?.open_in_paint);
      if (!art) {
        isError = true;
        result = { error: "Could not generate reference image" };
      } else {
        result = { ok: true, filename: art.filename, filePath: art.filePath, mode: art.mode, note: "Reference image pinned in Lavisto's Reference Card and saved to Pictures/Lavisto Art." };
      }
    } else if (name === "run_desktop_routine") {
      const res = await runRoutineByQuery(args?.name || "", true);
      result = { ok: true, routine: res.routine?.name, actionsDone: res.actionsDone || [] };
    } else if (name === "search_local_files") {
      const params = new URLSearchParams();
      if (args?.query) params.set("q", args.query);
      if (args?.extension) params.set("ext", args.extension);
      showToolToast(`Searching local files${args?.query ? `: ${args.query}` : ""}...`);
      const res = await api(`/api/files/search?${params.toString()}`);
      result = { ok: true, files: (res.items || []).slice(0, 10) };
    } else if (name === "read_local_file") {
      const path = args?.path || "";
      const res = await readLocalFileIntoLive(path, path.split(/[\\/]/).pop() || "file", args?.question || "", true);
      result = { ok: true, result: res.result };
    } else {
      isError = true;
      result = { error: `Unknown tool: ${name}` };
    }
    })(), toolTimeoutMs, name || "tool");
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
// Gemini Live Interactions WebRTC Session (Stage 2: Continuity & Resilience)
// =========================================================================
function persistConversationTurn(source, text) {
  const clean = String(text || "").trim();
  if (!clean || state.config?.privacyPaused || state.sensitiveActive) return;
  const activeApp = state.activeCoachApp?.key || state.lastActiveApp || "";
  api("/api/conversation", {
    method: "POST",
    body: JSON.stringify({ source, text: clean, activeApp }),
  }).catch(() => {});
}

function clearTokenRenewTimer() {
  if (state.tokenRenewTimer) {
    clearTimeout(state.tokenRenewTimer);
    state.tokenRenewTimer = null;
  }
}

function scheduleTokenRenewal(expiresAtISO) {
  clearTokenRenewTimer();
  if (!expiresAtISO) return;
  const expMs = Date.parse(expiresAtISO);
  if (!Number.isFinite(expMs)) return;
  state.tokenExpiresAt = expMs;
  // Renew 15 minutes before expiry (minimum 60s delay) so long sessions never hit an expired token.
  const delay = Math.max(60_000, expMs - Date.now() - 15 * 60_000);
  state.tokenRenewTimer = setTimeout(async () => {
    state.tokenRenewTimer = null;
    if (!state.shouldStayLive || !state.interactionId || state.config?.privacyPaused) return;
    try {
      const renewed = await api("/api/live/renew", {
        method: "POST",
        body: JSON.stringify({ interactionId: state.interactionId }),
      });
      if (renewed?.authToken) {
        state.authToken = renewed.authToken;
        scheduleTokenRenewal(renewed.tokenExpiresAt);
      }
    } catch {}
  }, delay);
}

function clearReconnectTimer() {
  if (state.reconnectTimer) {
    clearTimeout(state.reconnectTimer);
    state.reconnectTimer = null;
  }
}

function scheduleAutoReconnect(reason = "") {
  if (!state.shouldStayLive || state.isLive || state.isConnecting || !state.hasApiKey) return;
  clearReconnectTimer();
  const delays = [2000, 5000, 10000, 20000];
  const delay = delays[Math.min(state.reconnectAttempt, delays.length - 1)];
  state.reconnectAttempt++;
  setStatus("connecting", `Reconnecting (${Math.round(delay / 1000)}s)...`);
  if (reason) showToolToast(reason);
  state.reconnectTimer = setTimeout(() => {
    state.reconnectTimer = null;
    if (state.shouldStayLive && !state.isLive && !state.isConnecting) {
      startLiveSession(false);
    }
  }, delay);
}

window.addEventListener("online", () => {
  if (state.shouldStayLive && !state.isLive && !state.isConnecting) {
    state.reconnectAttempt = 0;
    scheduleAutoReconnect("Network restored — reconnecting Lavisto...");
  }
});

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && state.shouldStayLive && !state.isLive && !state.isConnecting) {
    state.reconnectAttempt = 0;
    scheduleAutoReconnect("Resuming live session...");
  }
});

async function startLiveSession(forceMediaRebuild = false) {
  if (state.isConnecting || state.isLive) return;
  if (state.config && !state.config.privacyOnboardingCompleted) {
    openFirstRunPrivacyModal();
    return;
  }
  if (state.config?.privacyPaused) {
    showToolToast("Privacy Pause is ON — click the Shield icon (or Ctrl+Shift+P) to resume sensors first.");
    return;
  }
  if (!state.hasApiKey) {
    els.setupModal.classList.remove("hidden");
    return;
  }

  clearReconnectTimer();
  showError("");
  state.shouldStayLive = true;
  state.isConnecting = true;
  updateLiveButton();
  setStatus("connecting", "Connecting...");

  try {
    const mediaStream = await ensureLocalMedia(forceMediaRebuild);
    await applySpeakerDevice();
    const { interactionId, authToken, tokenExpiresAt } = await api("/api/live/session", { method: "POST" });
    state.interactionId = interactionId;
    state.authToken = authToken;
    scheduleTokenRenewal(tokenExpiresAt);
    await connectWebRTC(interactionId, authToken, mediaStream);
    api("/api/transparency/sent", {
      method: "POST",
      body: JSON.stringify({
        kind: "live_session",
        source: "gemini_live_webrtc",
        summary: `Started Gemini Live session (camera=${state.cameraOn && state.config?.allowCamera ? "on" : "off"}, mic=${state.micOn && state.config?.allowMicrophone ? "on" : "off"})`,
        userConfirmed: true,
      }),
    }).then(() => loadSentLogUI()).catch(() => {});
  } catch (err) {
    state.isConnecting = false;
    state.isLive = false;
    updateLiveButton();
    const msg = err.message || "Could not connect to Gemini Live.";
    // Only stop auto-retrying on explicit auth/key errors
    if (msg.includes("401") || msg.includes("403") || msg.includes("API key")) {
      state.shouldStayLive = false;
      setStatus("idle", "Ready");
      showError(msg);
    } else if (state.shouldStayLive) {
      scheduleAutoReconnect("Connection hiccup — retrying automatically...");
    } else {
      setStatus("idle", "Ready");
      showError(msg);
    }
  }
}

async function connectWebRTC(interactionId, authToken, mediaStream) {
  const outboundStream = buildOutboundMediaStream(mediaStream);
  const clientAi = new GoogleGenAI({ apiKey: authToken, apiVersion: "v1beta" });
  const transport = new InteractionWebRTCTransport({
    mediaStream: outboundStream,
    audioElement: els.remoteAudio,
    onPeerConnection: (pc) => {
      pc.addEventListener("track", (event) => {
        if (event.track.kind === "audio") {
          const stream = event.streams?.[0] || new MediaStream([event.track]);
          attachAudioAnalyser(stream, "remote");
        }
      });
      pc.addEventListener("connectionstatechange", () => {
        if ((pc.connectionState === "failed" || pc.connectionState === "disconnected") && state.shouldStayLive) {
          if (state.session === session) {
            state.isLive = false;
            state.session = null;
            state.transport = null;
            stopSystemAudioLoop();
            scheduleAutoReconnect("Connection dropped — reconnecting...");
          }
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
  state.reconnectAttempt = 0;
  applyEffectiveMicState();
  updateLiveButton();
  setStatus("live", "Seeing & Listening");
  renderCaptions();
  syncScreenWatchLoop();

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
          upsertTranscript(ev.transcript_id, ev.source || "model", ev.text || "", false);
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
          upsertTranscript(ev.transcript_id, cur.source, ev.text || "", true);
          renderCaptions();
        } else if (ev.event_type === "output.transcript.stop") {
          const cur = state.captions.get(ev.transcript_id);
          if (cur) {
            if (ev.text) {
              cur.text = ev.text;
              upsertTranscript(ev.transcript_id, cur.source, ev.text, false);
            }
            cur.updatedAt = Date.now();
            persistConversationTurn(cur.source, cur.text);
            renderCaptions();
          }
        } else if (ev.event_type === "output.interrupted") {
          setStatus("live", "Seeing & Listening");
          renderCaptions();
        } else if (ev.event_type === "function_call") {
          handleFunctionCall(ev).catch((e) => console.warn("Tool error:", e));
        } else if (ev.event_type === "interaction.requires_reconnection") {
          showToolToast("Refreshing live session connection...");
          try { await session.detach(); } catch {}
          if (state.shouldStayLive && state.mediaStream && !state.config?.privacyPaused) {
            let reconnected = false;
            // First try renewing token on the SAME interactionId to preserve live server-side thread.
            if (state.interactionId) {
              try {
                const renewed = await api("/api/live/renew", {
                  method: "POST",
                  body: JSON.stringify({ interactionId: state.interactionId }),
                });
                state.authToken = renewed.authToken;
                scheduleTokenRenewal(renewed.tokenExpiresAt);
                await connectWebRTC(state.interactionId, state.authToken, state.mediaStream);
                reconnected = true;
              } catch {}
            }
            // Fallback: start a fresh interaction pre-seeded with recent conversation continuity.
            if (!reconnected) {
              try {
                const fresh = await api("/api/live/session", { method: "POST" });
                state.interactionId = fresh.interactionId;
                state.authToken = fresh.authToken;
                scheduleTokenRenewal(fresh.tokenExpiresAt);
                await connectWebRTC(state.interactionId, state.authToken, state.mediaStream);
              } catch (err) {
                scheduleAutoReconnect("Reconnecting live companion...");
              }
            }
          }
          return;
        } else if (ev.event_type === "error") {
          showError(ev.error?.message || ev.message || "Live session error");
        }
      }
    } catch (err) {
      if (state.shouldStayLive) console.warn("Live receive ended:", err);
    } finally {
      if (state.session === session) {
        state.isLive = false;
        state.isConnecting = false;
        state.session = null;
        state.transport = null;
        stopSystemAudioLoop();
        clearInterval(state.screenWatchTimer);
        state.screenWatchTimer = null;
        clearInterval(state.usageHeartbeatTimer);
        state.usageHeartbeatTimer = null;
        updateLiveButton();
        if (state.shouldStayLive && !state.config?.privacyPaused) {
          scheduleAutoReconnect("Reconnecting live companion...");
        } else {
          setStatus("idle", state.config?.privacyPaused ? "Privacy Paused" : "Paused");
        }
        renderCaptions();
      }
    }
  })();

  // Stage 6 / P2: Track live session duration every 60 seconds for usage dashboard & quota alerts
  clearInterval(state.usageHeartbeatTimer);
  state.usageHeartbeatTimer = setInterval(() => {
    if (state.isLive && !state.config?.privacyPaused) {
      api("/api/usage/heartbeat", { method: "POST", body: JSON.stringify({ minutes: 1 }) })
        .then((res) => {
          loadUsageUI();
          if (res?.quota?.liveExceeded) {
            showError("Monthly live voice quota reached — upgrade your plan or switch to BYOK (Own Gemini Key) for unlimited usage.");
          }
        })
        .catch(() => {});
    }
  }, 60000);
}

async function stopLiveSession() {
  state.shouldStayLive = false;
  clearReconnectTimer();
  clearTokenRenewTimer();
  stopSystemAudioLoop();
  clearInterval(state.screenWatchTimer);
  state.screenWatchTimer = null;
  clearInterval(state.usageHeartbeatTimer);
  state.usageHeartbeatTimer = null;
  const sess = state.session;
  state.session = null;
  state.transport = null;
  state.isLive = false;
  state.isConnecting = false;
  updateLiveButton();
  setStatus("idle", state.config?.privacyPaused ? "Privacy Paused" : "Ready");
  if (state.config?.subtitleOverlay) {
    state.lastSubtitleSent = "";
    api("/api/desktop/subtitle", { method: "POST", body: JSON.stringify({ enabled: false, speaker: "", text: "" }) }).catch(() => {});
  }
  if (sess) {
    try { await sess.complete(); } catch { try { await sess.detach(); } catch {} }
  }
  // Always release hardware webcam & microphone tracks when ending Live (LED off immediately).
  releaseAllHardwareMedia();
  updatePrivacyUI();
  renderCaptions();
  loadUsageUI();
}

// =========================================================================
// Controls, Hotkeys, Push-to-Talk & Auto-Updater
// =========================================================================
async function toggleMic() {
  if (state.config?.privacyPaused || state.config?.allowMicrophone === false) {
    showToolToast("Microphone blocked by Privacy Controls (Studio → Desktop)");
    return;
  }
  state.micEnabled = !state.micEnabled;
  applyEffectiveMicState();
  api("/api/config", { method: "POST", body: JSON.stringify({ micEnabled: state.micEnabled }) }).catch(() => {});
}

window.__lavistoGlobalMicHotkey = () => {
  toggleMic();
  showToolToast(state.micEnabled ? "Microphone Unmuted" : "Microphone Muted");
};

async function toggleCamera() {
  if (state.config?.privacyPaused || state.config?.allowCamera === false) {
    showToolToast("Camera blocked by Privacy Controls (Studio → Desktop)");
    return;
  }
  state.camEnabled = !state.camEnabled;
  api("/api/config", { method: "POST", body: JSON.stringify({ cameraEnabled: state.camEnabled }) }).catch(() => {});
  if (!state.camEnabled) {
    // P0 Privacy: actually STOP hardware video tracks so the webcam LED turns OFF!
    if (state.mediaStream) {
      for (const t of state.mediaStream.getVideoTracks()) {
        try { t.stop(); state.mediaStream.removeTrack(t); } catch {}
      }
    }
    if (state.transport) {
      try { state.transport.setVideoEnabled(false); } catch {}
    }
    updateMediaButtons();
    showToolToast("Camera hardware released (LED off)");
  } else {
    updateMediaButtons();
    if (state.isLive) {
      showToolToast("Turning webcam back on...");
      await stopLiveSession();
      await startLiveSession(true);
    }
  }
}

async function toggleScreenWatch() {
  if (state.config?.privacyPaused || state.config?.allowScreenCapture === false) {
    showToolToast("Screen capture blocked by Privacy Controls (Studio → Desktop)");
    return;
  }
  const wantOn = !state.screenWatch;
  const payload = { continuousScreenWatch: wantOn };
  if (wantOn && !state.config?.screenMonitorConsent) {
    const agreed = await requestExplicitConsent("screen");
    if (!agreed) {
      showToolToast("Continuous Screen Monitoring stays OFF");
      return;
    }
    payload.screenMonitorConsent = true;
  }
  try {
    const res = await api("/api/config", { method: "POST", body: JSON.stringify(payload) });
    if (res.config) state.config = res.config;
    state.screenWatch = !!state.config?.continuousScreenWatch;
    updatePrivacyUI();
    updateMediaButtons();
    if (state.screenWatch) {
      showToolToast(state.isLive ? "Continuous Screen Watch ON" : "Screen Watch armed — tap Go Live");
    } else {
      showToolToast("Screen Watch paused");
    }
    syncScreenWatchLoop();
  } catch (err) {
    showError(err.message);
  }
}

async function setSystemAudioEnabled(enabled) {
  state.sysAudioEnabled = !!enabled;
  if (state.config) state.config.systemAudioEnabled = state.sysAudioEnabled;
  if (els.toggleSysAudio) els.toggleSysAudio.checked = state.sysAudioEnabled;
  updateMediaButtons();
  api("/api/config", { method: "POST", body: JSON.stringify({ systemAudioEnabled: state.sysAudioEnabled }) }).catch(() => {});
  if (state.isLive) {
    showToolToast(state.sysAudioEnabled ? "Connecting PC speaker audio (WASAPI)..." : "PC speaker audio off — reconnecting...");
    await stopLiveSession();
    await startLiveSession(false);
  } else {
    showToolToast(state.sysAudioEnabled ? "PC Speaker Listening armed — tap Go Live" : "PC Speaker Listening off");
  }
}

// Global in-app Emergency Stop shortcut (Ctrl+Shift+X) + Push-to-Talk via Spacebar
window.addEventListener("keydown", (e) => {
  if (e.ctrlKey && e.shiftKey && (e.key === "X" || e.key === "x" || e.code === "KeyX") && !e.repeat) {
    e.preventDefault();
    triggerEmergencyStop();
    return;
  }
  if (!state.config?.pushToTalk || e.code !== "Space" || e.repeat) return;
  const tag = document.activeElement?.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
  e.preventDefault();
  state.pttHeld = true;
  applyEffectiveMicState();
});

window.addEventListener("keyup", (e) => {
  if (!state.config?.pushToTalk || e.code !== "Space") return;
  if (state.pttHeld) {
    state.pttHeld = false;
    applyEffectiveMicState();
  }
});

// Native borderless window drag from topbar (or directly on portrait in Mini Orb mode)
els.dragHandle.addEventListener("mousedown", (e) => {
  if (e.button !== 0 || e.detail >= 2) return;
  api("/api/window/drag", { method: "POST" }).catch(() => {});
});
els.dragHandle.addEventListener("dblclick", () => {
  const next = document.body.dataset.mode === "mini" ? "floating" : "mini";
  setWindowMode(next);
});

els.avatarCanvas.addEventListener("mousedown", (e) => {
  if (e.button !== 0 || document.body.dataset.mode !== "mini" || e.detail >= 2) return;
  api("/api/window/drag", { method: "POST" }).catch(() => {});
});
els.avatarCanvas.addEventListener("dblclick", () => {
  if (document.body.dataset.mode === "mini") {
    setWindowMode("floating");
  }
});

window.addEventListener("keydown", (e) => {
  if (!e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
  const tag = (document.activeElement?.tagName || "").toUpperCase();
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
  const map = { "1": "mini", "2": "floating", "3": "docked", "4": "studio" };
  if (map[e.key]) {
    e.preventDefault();
    setWindowMode(map[e.key]);
  }
});

window.__lavistoSystemResume = () => {
  resizeCanvas();
  if (state.shouldStayLive && !state.isLive && !state.isConnecting && !state.config?.privacyPaused) {
    state.reconnectAttempt = 0;
    scheduleAutoReconnect("PC woke from sleep — reconnecting Lavisto...");
  }
};

els.btnLive.addEventListener("click", () => (state.isLive || state.isConnecting ? stopLiveSession() : startLiveSession()));
els.btnMic.addEventListener("click", toggleMic);
els.btnCam.addEventListener("click", toggleCamera);
els.webcamPip.addEventListener("click", toggleCamera);
els.btnScreen.addEventListener("click", toggleScreenWatch);
els.btnSnip?.addEventListener("click", () => triggerSnipToAsk(false));
els.btnSnipStudio?.addEventListener("click", () => triggerSnipToAsk(false));
els.btnSysAudio?.addEventListener("click", () => setSystemAudioEnabled(!state.sysAudioEnabled));
els.toggleSysAudio?.addEventListener("change", () => setSystemAudioEnabled(els.toggleSysAudio.checked));
els.btnLearn.addEventListener("click", () => (state.learningActive ? stopLearningFlow() : startLearningFlow()));
els.btnLearnStudio.addEventListener("click", () => (state.learningActive ? stopLearningFlow() : startLearningFlow()));

async function setDesktopAutomationEnabled(wantOn) {
  if (wantOn && state.config?.privacyPaused) {
    updatePrivacyUI();
    showToolToast("Resume Privacy Pause before enabling Desktop Automation");
    return;
  }
  const payload = { allowUIControl: !!wantOn };
  if (wantOn && (!state.config?.automationConsent || state.emergencyStopped)) {
    const agreed = await requestExplicitConsent("automation");
    if (!agreed) {
      updatePrivacyUI();
      showToolToast("Desktop Automation remains OFF");
      return;
    }
    payload.automationConsent = true;
  }
  try {
    const res = await api("/api/privacy", { method: "POST", body: JSON.stringify(payload) });
    if (res.config) state.config = res.config;
    state.emergencyStopped = !!res.emergencyStopped;
    updatePrivacyUI();
    showToolToast(state.config?.allowUIControl
      ? "Desktop Automation enabled (Ctrl+Shift+X or ESC stops immediately)"
      : "Desktop Automation disabled (Voice & Tracing Guides only)");
  } catch (err) {
    updatePrivacyUI();
    showError(err.message);
  }
}

els.toggleUiControl.addEventListener("change", () => setDesktopAutomationEnabled(els.toggleUiControl.checked));
els.toggleUiControlPrivacy?.addEventListener("change", () => setDesktopAutomationEnabled(els.toggleUiControlPrivacy.checked));

els.toggleAutoCoach?.addEventListener("change", () => {
  const autoAppCoach = els.toggleAutoCoach.checked;
  state.config.autoAppCoach = autoAppCoach;
  api("/api/config", { method: "POST", body: JSON.stringify({ autoAppCoach }) }).catch(() => {});
  showToolToast(autoAppCoach ? "Auto Paint & App Coach ON" : "Auto Paint & App Coach paused");
});

els.badgeCoachApp?.addEventListener("click", () => {
  triggerAppCoach().catch((err) => showError(err.message));
});

els.badgeClearGuide?.addEventListener("click", async () => {
  await api("/api/desktop/canvas-guide/clear", { method: "POST" }).catch(() => {});
  els.badgeClearGuide.classList.add("hidden");
  showToolToast("Tracing guide cleared");
});

els.badgeDroppedFile?.addEventListener("click", () => {
  state.droppedFile = null;
  els.badgeDroppedFile.classList.add("hidden");
  showToolToast("Cleared attached file context");
});

function readFileAsBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const s = String(reader.result || "");
      const idx = s.indexOf(",");
      resolve(idx >= 0 ? s.slice(idx + 1) : s);
    };
    reader.onerror = () => reject(new Error("Could not read file"));
    reader.readAsDataURL(file);
  });
}

function resizeImageToJpegBase64(file, maxSide = 1280) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const img = new Image();
      img.onload = () => {
        const c = document.createElement("canvas");
        const scale = Math.min(1, maxSide / Math.max(img.width, img.height));
        c.width = Math.max(1, Math.round(img.width * scale));
        c.height = Math.max(1, Math.round(img.height * scale));
        c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
        const dataUrl = c.toDataURL("image/jpeg", 0.85);
        resolve(dataUrl.slice(dataUrl.indexOf(",") + 1));
      };
      img.onerror = () => reject(new Error("Could not decode image"));
      img.src = reader.result;
    };
    reader.onerror = () => reject(new Error("Could not read image"));
    reader.readAsDataURL(file);
  });
}

async function handleDroppedFile(file) {
  if (!file) return;
  if (file.size > 12 * 1024 * 1024) {
    showError("File is larger than 12 MB. Please drop a smaller PDF, image, or document.");
    return;
  }
  showError("");
  showToolToast(`Reading ${file.name} with Gemini...`);
  try {
    const name = file.name || "file";
    const lowName = name.toLowerCase();
    let mimeType = file.type || "";
    let dataBase64 = "";
    let textContent = "";

    if (mimeType.startsWith("image/") || /\.(png|jpe?g|webp|gif|bmp)$/.test(lowName)) {
      mimeType = "image/jpeg";
      dataBase64 = await resizeImageToJpegBase64(file, 1280);
    } else if (mimeType === "application/pdf" || lowName.endsWith(".pdf")) {
      mimeType = "application/pdf";
      dataBase64 = await readFileAsBase64(file);
    } else {
      mimeType = mimeType || "text/plain";
      textContent = await file.text();
    }

    const res = await api("/api/analyze-file", {
      method: "POST",
      body: JSON.stringify({
        filename: name,
        mimeType,
        dataBase64,
        textContent,
        question: els.chatInput.value.trim(),
      }),
    });
    const info = res.result || {};
    state.droppedFile = info;
    if (els.badgeDroppedFile) {
      const shortName = name.length > 20 ? name.slice(0, 18) + "…" : name;
      els.badgeDroppedFile.textContent = `FILE · ${shortName} ×`;
      els.badgeDroppedFile.classList.remove("hidden");
    }

    if (!state.isLive || !state.session) {
      await startLiveSession();
    }
    if (state.session) {
      if (mimeType === "image/jpeg" && dataBase64) {
        await state.session.send({ event_type: "input.video.append", data: dataBase64, mime_type: "image/jpeg" }).catch(() => {});
      }
      const kp = (info.keyPoints || []).map((k, i) => `${i + 1}. ${k}`).join(" | ");
      const cue = `[DROPPED FILE ANALYZED: "${name}"]: Summary: ${info.summary || ""}. Key Points: ${kp}. Reference Details: ${info.context || ""}. Warmly summarize this file in 2-3 short spoken sentences and invite the user to ask any questions about it.`;
      await state.session.send({
        event_type: "input",
        content: [{ type: "text", text: cue }],
        mode: "immediate",
      });
      showToolToast(`Loaded ${name} — ask Lavisto anything about it!`);
    }
  } catch (err) {
    showError(err.message);
  }
}

els.btnAttach?.addEventListener("click", () => els.fileAttachInput?.click());
els.fileAttachInput?.addEventListener("change", () => {
  const f = els.fileAttachInput.files?.[0];
  els.fileAttachInput.value = "";
  if (f) handleDroppedFile(f);
});

let dragDepth = 0;
window.addEventListener("dragenter", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  e.preventDefault();
  dragDepth++;
  els.dropOverlay?.classList.remove("hidden");
});
window.addEventListener("dragover", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = "copy";
});
window.addEventListener("dragleave", (e) => {
  if (!e.dataTransfer?.types?.includes("Files")) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) els.dropOverlay?.classList.add("hidden");
});
window.addEventListener("drop", (e) => {
  if (!e.dataTransfer?.files?.length) return;
  e.preventDefault();
  dragDepth = 0;
  els.dropOverlay?.classList.add("hidden");
  handleDroppedFile(e.dataTransfer.files[0]);
});

const saveBriefingSettings = () => {
  const briefingEnabled = !!els.toggleBriefing?.checked;
  const briefingTime = els.inputBriefingTime?.value || "09:00";
  const briefingTopics = (els.inputBriefingTopics?.value || "").trim();
  state.config.briefingEnabled = briefingEnabled;
  state.config.briefingTime = briefingTime;
  state.config.briefingTopics = briefingTopics;
  api("/api/config", {
    method: "POST",
    body: JSON.stringify({ briefingEnabled, briefingTime, briefingTopics }),
  }).catch(() => {});
};

els.toggleBriefing?.addEventListener("change", () => {
  saveBriefingSettings();
  showToolToast(els.toggleBriefing.checked ? `Daily Briefing set for ${els.inputBriefingTime?.value || "09:00"}` : "Daily Briefing paused");
});
els.inputBriefingTime?.addEventListener("change", () => {
  saveBriefingSettings();
  showToolToast(`Briefing time saved: ${els.inputBriefingTime.value}`);
});
els.inputBriefingTopics?.addEventListener("blur", saveBriefingSettings);
els.btnBriefingNow?.addEventListener("click", () => {
  triggerMorningBriefing().catch((err) => showError(err.message));
});

els.selectVoice?.addEventListener("change", async () => {
  const voice = els.selectVoice.value;
  state.config.voice = voice;
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify({ voice }) });
    if (state.isLive) {
      showToolToast(`Switching voice to ${voice}...`);
      await stopLiveSession();
      await startLiveSession(false);
    } else {
      showToolToast(`Voice set to ${voice}`);
    }
  } catch (err) {
    showError(err.message);
  }
});

els.selectLang?.addEventListener("change", async () => {
  const language = els.selectLang.value;
  state.config.language = language;
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify({ language }) });
    if (state.isLive) {
      showToolToast(`Switching language to ${language === "auto" ? "Auto-Detect" : language}...`);
      await stopLiveSession();
      await startLiveSession(false);
    } else {
      showToolToast(`Language set to ${language === "auto" ? "Auto-Detect" : language}`);
    }
  } catch (err) {
    showError(err.message);
  }
});

els.selectVoiceSensitivity?.addEventListener("change", async () => {
  const voiceSensitivity = els.selectVoiceSensitivity.value || "balanced";
  state.config.voiceSensitivity = voiceSensitivity;
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify({ voiceSensitivity }) });
    if (state.isLive) {
      showToolToast(`Updating voice sensitivity (${voiceSensitivity})...`);
      await stopLiveSession();
      await startLiveSession(false);
    } else {
      showToolToast(`Voice pickup set to ${voiceSensitivity}`);
    }
  } catch (err) {
    showError(err.message);
  }
});

els.chatForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const text = els.chatInput.value.trim();
  if (!text) return;
  els.chatInput.value = "";
  if (!state.isLive || !state.session) await startLiveSession();
  if (state.session) {
    const id = `local-${Date.now()}`;
    state.captions.set(id, { source: "user", text, updatedAt: Date.now() });
    upsertTranscript(id, "user", text, false);
    persistConversationTurn("user", text);
    renderCaptions();
    try {
      await state.session.send({ event_type: "input", content: [{ type: "text", text }], mode: "immediate" });
    } catch (err) {
      showError(err.message);
    }
  }
});

// Window mode & chrome buttons
async function setWindowMode(mode) {
  syncModeUI(mode);
  await api("/api/window/mode", { method: "POST", body: JSON.stringify({ mode }) }).catch(() => {});
}
els.btnMini.addEventListener("click", () => setWindowMode("mini"));
els.btnFloating.addEventListener("click", () => setWindowMode("floating"));
els.btnDocked.addEventListener("click", () => setWindowMode("docked"));
els.btnStudio.addEventListener("click", () => setWindowMode("studio"));
els.btnHideTray.addEventListener("click", () => api("/api/window/hide", { method: "POST" }).catch(() => {}));
els.btnQuit.addEventListener("click", () => api("/api/window/quit", { method: "POST" }).catch(() => {}));

function updateCopilotPill(st) {
  if (!st || !st.enabled) {
    els.copilotStatusPill.textContent = "Default Windows";
    els.copilotStatusPill.style.color = "";
    return;
  }
  const keys = [];
  if (st.winCRegistered) keys.push("Win+C");
  if (st.copilotKeyRegistered) keys.push("Copilot Key");
  els.copilotStatusPill.textContent = keys.length ? `Active (${keys.join(" · ")})` : "Active (Copilot Hidden)";
  els.copilotStatusPill.style.color = "#6ee7b7";
}

els.toggleCopilotTakeover.addEventListener("change", async () => {
  const enabled = els.toggleCopilotTakeover.checked;
  if (enabled) {
    const ok = await requestActionConfirmation(
      "Confirm Windows Copilot Takeover",
      "Enabling this modifies your per-user Windows registry to hide the taskbar Copilot button and bind Win+C to Lavisto.",
      ["100% reversible anytime by turning this toggle off."],
      "Approve & Enable"
    );
    if (!ok) {
      els.toggleCopilotTakeover.checked = false;
      return;
    }
  }
  try {
    const st = await api("/api/desktop/copilot", {
      method: "POST",
      body: JSON.stringify({ enabled, confirmed: enabled }),
    });
    state.config.replaceCopilot = enabled;
    updateCopilotPill(st);
    loadAuditLogUI();
    if (enabled) {
      els.toggleAutoStart.checked = true;
      showToolToast("Lavisto took over Windows Copilot (Win+C / Copilot Key)!");
    } else {
      showToolToast("Restored default Windows Copilot");
    }
  } catch (err) {
    els.toggleCopilotTakeover.checked = !enabled;
    showError(err.message);
  }
});

els.btnDockCopilot.addEventListener("click", () => setWindowMode("docked"));
els.btnCopilotKeySettings.addEventListener("click", () => {
  api("/api/desktop/system", {
    method: "POST",
    body: JSON.stringify({ action: "open_copilot_key_settings" }),
  }).catch((e) => showError(e.message));
});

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

els.toggleFrameless.addEventListener("change", async () => {
  const frameless = els.toggleFrameless.checked;
  state.config.framelessFloating = frameless;
  await api("/api/window/frameless", { method: "POST", body: JSON.stringify({ frameless }) }).catch(() => {});
});

els.sliderOpacity.addEventListener("input", () => {
  const op = Number(els.sliderOpacity.value);
  els.opacityVal.textContent = `${op}%`;
  state.config.opacity = op;
  api("/api/window/opacity", { method: "POST", body: JSON.stringify({ opacity: op }) }).catch(() => {});
});

els.togglePtt.addEventListener("change", () => {
  state.config.pushToTalk = els.togglePtt.checked;
  state.pttHeld = false;
  applyEffectiveMicState();
  api("/api/config", { method: "POST", body: JSON.stringify({ pushToTalk: state.config.pushToTalk }) }).catch(() => {});
});

els.toggleAutoMute.addEventListener("change", () => {
  state.config.autoMuteMeetings = els.toggleAutoMute.checked;
  api("/api/config", { method: "POST", body: JSON.stringify({ autoMuteMeetings: state.config.autoMuteMeetings }) }).catch(() => {});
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

els.toggleStartMinimized?.addEventListener("change", async () => {
  const enabled = els.toggleStartMinimized.checked;
  state.config.startMinimized = enabled;
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify({ startMinimized: enabled }) });
    showToolToast(enabled ? "Will boot quietly into system tray" : "Will open visibly on startup");
  } catch (err) {
    els.toggleStartMinimized.checked = !enabled;
    showError(err.message);
  }
});

els.snapCornerRow?.addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-snap]");
  if (!btn) return;
  const corner = btn.dataset.snap;
  try {
    await api("/api/window/snap", { method: "POST", body: JSON.stringify({ corner }) });
    showToolToast(`Snapped window to ${corner.replace("-", " ")}`);
  } catch (err) {
    showError(err.message);
  }
});

// v2.6.0 Reference Art Card, Smart Clipboard, Subtitles, Translation, Wellness, Routines & File Finder Listeners
els.btnRefClose?.addEventListener("click", () => {
  els.refImageCard?.classList.add("hidden");
});
els.btnRefPaint?.addEventListener("click", () => {
  openCurrentArtInPaint().catch((err) => showError(err.message));
});
els.btnRefTrace?.addEventListener("click", async () => {
  const prompt = state.currentArt?.prompt || "simple drawing";
  if (!state.isLive || !state.session) await startLiveSession();
  if (state.session) {
    showToolToast(`Asking Lavisto to project tracing guide for "${prompt.slice(0, 28)}"...`);
    await state.session.send({
      event_type: "input",
      content: [{ type: "text", text: `Please call draw_canvas_guide right now for "${prompt}" so I can trace this reference artwork directly on my Microsoft Paint canvas!` }],
      mode: "immediate",
    }).catch(() => {});
  }
});

els.btnClipClose?.addEventListener("click", () => {
  els.clipboardPillBar?.classList.add("hidden");
  clearTimeout(state.clipHideTimer);
});
for (const btn of document.querySelectorAll(".clip-act-btn[data-clip-act]")) {
  btn.addEventListener("click", () => {
    const act = btn.dataset.clipAct;
    if (act) handleClipboardAction(act);
  });
}

els.routineForm?.addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = (els.routineName?.value || "").trim();
  const rawApps = (els.routineApps?.value || "").trim();
  if (!name) return;
  const openApps = rawApps ? rawApps.split(",").map((s) => s.trim()).filter(Boolean) : [];
  if (els.routineName) els.routineName.value = "";
  if (els.routineApps) els.routineApps.value = "";
  try {
    await api("/api/routines", {
      method: "POST",
      body: JSON.stringify({ name, openApps, windowMode: "docked" }),
    });
    loadRoutinesUI();
    showToolToast(`Saved routine "${name}"!`);
  } catch (err) {
    showError(err.message);
  }
});

els.artForm?.addEventListener("submit", async (e) => {
  e.preventDefault();
  const prompt = (els.artPromptInput?.value || "").trim();
  if (!prompt) return;
  await generateArtReference(prompt, false);
});

els.fileSearchForm?.addEventListener("submit", async (e) => {
  e.preventDefault();
  const q = (els.fileSearchInput?.value || "").trim();
  await searchLocalFilesUI(q);
});

els.toggleSubtitles?.addEventListener("change", () => {
  const enabled = els.toggleSubtitles.checked;
  if (state.config) state.config.subtitleOverlay = enabled;
  updateMediaButtons();
  api("/api/config", { method: "POST", body: JSON.stringify({ subtitleOverlay: enabled }) }).catch(() => {});
  if (!enabled) {
    state.lastSubtitleSent = "";
    api("/api/desktop/subtitle", { method: "POST", body: JSON.stringify({ enabled: false, speaker: "", text: "" }) }).catch(() => {});
    showToolToast("Floating Desktop Subtitles off");
  } else {
    pushSubtitleOverlay(resolveCurrentAdvisor().name, "Live subtitles active — speak anytime.", true);
    showToolToast("Floating Desktop Subtitle Bar ON");
  }
});

els.selectTranslateLang?.addEventListener("change", async () => {
  const translateTargetLang = els.selectTranslateLang.value;
  if (state.config) state.config.translateTargetLang = translateTargetLang;
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify({ translateTargetLang }) });
    if (state.isLive) {
      showToolToast(translateTargetLang ? `Live Translation → ${translateTargetLang}...` : "Normal Conversation Mode...");
      await stopLiveSession();
      await startLiveSession(false);
    } else {
      showToolToast(translateTargetLang ? `Live Translation armed (${translateTargetLang})` : "Live Translation off");
    }
  } catch (err) {
    showError(err.message);
  }
});

els.toggleSmartClipboard?.addEventListener("change", async () => {
  const wantOn = els.toggleSmartClipboard.checked;
  if (wantOn && (state.config?.privacyPaused || state.config?.allowClipboard === false)) {
    updatePrivacyUI();
    showToolToast("Enable Clipboard Reading & resume Privacy Pause first");
    return;
  }
  const payload = { smartClipboard: wantOn };
  if (wantOn && !state.config?.clipboardMonitorConsent) {
    const agreed = await requestExplicitConsent("clipboard");
    if (!agreed) {
      updatePrivacyUI();
      showToolToast("Clipboard Monitoring remains OFF");
      return;
    }
    payload.clipboardMonitorConsent = true;
  }
  try {
    const res = await api("/api/config", { method: "POST", body: JSON.stringify(payload) });
    if (res.config) state.config = res.config;
    if (!state.config?.smartClipboard) els.clipboardPillBar?.classList.add("hidden");
    updatePrivacyUI();
    showToolToast(state.config?.smartClipboard ? "Clipboard Monitoring ON (auto-masked on sensitive apps)" : "Clipboard Monitoring OFF");
  } catch (err) {
    updatePrivacyUI();
    showError(err.message);
  }
});

els.toggleWellness?.addEventListener("change", () => {
  const wellnessCoach = els.toggleWellness.checked;
  if (state.config) state.config.wellnessCoach = wellnessCoach;
  syncWellnessTimer();
  api("/api/config", { method: "POST", body: JSON.stringify({ wellnessCoach }) }).catch(() => {});
  showToolToast(wellnessCoach ? "Webcam Posture & 20-20-20 Eye Coach ON" : "Wellness Coach paused");
});

els.btnWellnessNow?.addEventListener("click", () => {
  triggerWellnessCheck(true).catch((err) => showError(err.message));
});

// P0 Privacy Controls, Emergency Stop & Consent Management Listeners
els.btnPrivacyPause?.addEventListener("click", () => setPrivacyPaused(!state.config?.privacyPaused));
els.btnPrivacyStudio?.addEventListener("click", () => setPrivacyPaused(!state.config?.privacyPaused));
els.btnEmergencyStop?.addEventListener("click", () => triggerEmergencyStop());
els.btnEmergencyStopStudio?.addEventListener("click", () => triggerEmergencyStop());
els.indAuto?.addEventListener("click", () => triggerEmergencyStop());
els.btnRevokeConsents?.addEventListener("click", async () => {
  try {
    const res = await api("/api/privacy", {
      method: "POST",
      body: JSON.stringify({
        screenMonitorConsent: false,
        clipboardMonitorConsent: false,
        automationConsent: false,
        continuousScreenWatch: false,
        smartClipboard: false,
        allowUIControl: false,
      }),
    });
    if (res.config) state.config = res.config;
    state.screenWatch = false;
    state.automationActive = false;
    syncScreenWatchLoop();
    els.clipboardPillBar?.classList.add("hidden");
    updatePrivacyUI();
    updateMediaButtons();
    showToolToast("Revoked screen monitoring, clipboard monitoring & automation consents");
  } catch (err) {
    showError(err.message);
  }
});
els.badgePrivacy?.addEventListener("click", () => {
  if (state.config?.privacyPaused) setPrivacyPaused(false);
});

async function patchPrivacyToggle(key, checked, label) {
  try {
    const res = await api("/api/privacy", { method: "POST", body: JSON.stringify({ [key]: checked }) });
    if (res.config) state.config = res.config;
    if (key === "allowCamera") {
      if (!checked) {
        state.camEnabled = false;
        if (state.mediaStream) {
          for (const t of state.mediaStream.getVideoTracks()) {
            try { t.stop(); state.mediaStream.removeTrack(t); } catch {}
          }
        }
        if (state.transport) {
          try { state.transport.setVideoEnabled(false); } catch {}
        }
      } else {
        state.camEnabled = state.config?.cameraEnabled !== false;
        if (state.isLive && state.camEnabled) {
          await stopLiveSession();
          await startLiveSession(true);
        }
      }
    } else if (key === "allowMicrophone") {
      if (!checked) {
        // Physically stop & release hardware microphone tracks (never just mute).
        state.micEnabled = false;
        if (state.mediaStream) {
          for (const t of state.mediaStream.getAudioTracks()) {
            try { t.stop(); state.mediaStream.removeTrack(t); } catch {}
          }
        }
        state.localAnalyser = null;
        applyEffectiveMicState();
      } else {
        state.micEnabled = state.config?.micEnabled !== false;
        if (state.isLive) {
          await stopLiveSession();
          await startLiveSession(true);
        } else {
          applyEffectiveMicState();
        }
      }
    } else if (key === "allowScreenCapture" && !checked) {
      state.screenWatch = false;
      syncScreenWatchLoop();
    } else if (key === "allowClipboard" && !checked) {
      els.clipboardPillBar?.classList.add("hidden");
    }
    updatePrivacyUI();
    updateMediaButtons();
    showToolToast(`${label} ${checked ? "allowed" : "blocked"}`);
  } catch (err) {
    showError(err.message);
  }
}

els.toggleAllowCam?.addEventListener("change", () => patchPrivacyToggle("allowCamera", els.toggleAllowCam.checked, "Camera hardware"));
els.toggleAllowMic?.addEventListener("change", () => patchPrivacyToggle("allowMicrophone", els.toggleAllowMic.checked, "Microphone hardware"));
els.toggleAllowScreen?.addEventListener("change", () => patchPrivacyToggle("allowScreenCapture", els.toggleAllowScreen.checked, "Screen capture"));
els.toggleAllowClipboard?.addEventListener("change", () => patchPrivacyToggle("allowClipboard", els.toggleAllowClipboard.checked, "Clipboard reading"));
els.toggleSensitiveMask?.addEventListener("change", () => patchPrivacyToggle("sensitiveWindowMask", els.toggleSensitiveMask.checked, "Sensitive window auto-mask"));

els.btnExportUsageCsv?.addEventListener("click", () => exportUsageFile("csv"));
els.btnExportUsageJson?.addEventListener("click", () => exportUsageFile("json"));
els.btnActivateLicense?.addEventListener("click", async () => {
  const licenseKey = (els.licenseKeyInput?.value || "").trim();
  const email = (els.licenseEmailInput?.value || "").trim();
  if (!licenseKey) {
    showError("Please paste your Lavisto license key (e.g. LAVISTO-PRO-...).");
    return;
  }
  try {
    const res = await api("/api/subscription/activate", { method: "POST", body: JSON.stringify({ licenseKey, email }) });
    if (els.licenseKeyInput) els.licenseKeyInput.value = "";
    showToolToast(`Activated ${res.plan?.displayName || "Plan"}!`);
    loadUsageUI();
  } catch (err) {
    showError(err.message);
  }
});
els.btnResetLicense?.addEventListener("click", async () => {
  try {
    await api("/api/subscription/reset", { method: "POST" });
    if (els.licenseEmailInput) els.licenseEmailInput.value = "";
    showToolToast("Switched back to BYOK (Own Gemini Key · Unlimited)");
    loadUsageUI();
  } catch (err) {
    showError(err.message);
  }
});
els.selectUpdateChannel?.addEventListener("change", async () => {
  const updateChannel = els.selectUpdateChannel.value || "stable";
  try {
    await api("/api/account", { method: "POST", body: JSON.stringify({ updateChannel }) });
    showToolToast(`Update channel set to ${updateChannel}`);
    loadUsageUI();
  } catch (err) {
    showError(err.message);
  }
});

// Studio tabs switching
for (const btn of document.querySelectorAll(".tab-btn")) {
  btn.addEventListener("click", () => {
    const target = btn.dataset.tab;
    document.querySelectorAll(".tab-btn").forEach((b) => b.classList.toggle("active", b === btn));
    document.querySelectorAll(".tab-panel").forEach((p) => p.classList.toggle("active", p.id === `tab-${target}`));
    if (target === "memory") {
      loadWorkflowsUI();
      loadRoutinesUI();
      loadMemoryUI();
      loadRemindersUI();
      loadNotesUI();
    } else if (target === "desktop") {
      refreshMediaDevices();
      loadUsageUI();
    }
  });
}

// Memory, Reminders, Notes, Transcript forms
els.memoryForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const fact = els.memoryInput.value.trim();
  if (!fact) return;
  els.memoryInput.value = "";
  await api("/api/memory", { method: "POST", body: JSON.stringify({ fact, category: "user" }) }).catch(() => {});
  loadMemoryUI();
  showToolToast("Saved to Living Memory");
});

els.reminderForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const message = els.reminderMsg.value.trim();
  const minutes = Number(els.reminderMin.value || 15);
  if (!message) return;
  els.reminderMsg.value = "";
  await api("/api/reminders", { method: "POST", body: JSON.stringify({ message, minutes }) }).catch(() => {});
  loadRemindersUI();
  showToolToast(`Reminder set for ${minutes} min`);
});

for (const chip of document.querySelectorAll(".chip-btn[data-quick-rem]")) {
  chip.addEventListener("click", async () => {
    const message = chip.dataset.quickRem;
    if (!message) return;
    const minutes = Number(chip.dataset.quickMin || 25);
    await api("/api/reminders", { method: "POST", body: JSON.stringify({ message, minutes }) }).catch(() => {});
    loadRemindersUI();
    showToolToast(`Timer set: ${minutes} min`);
  });
}

els.btnOpenNotesFolder.addEventListener("click", () => {
  api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target: "notes_folder" }) }).catch((e) => showError(e.message));
});

els.btnCopyTranscript.addEventListener("click", async () => {
  const advName = resolveCurrentAdvisor().name;
  const text = state.transcript.map((m) => `[${m.time}] ${m.source === "user" ? "You" : advName}: ${m.text}`).join("\n");
  if (!text) return;
  await api("/api/desktop/clipboard", { method: "POST", body: JSON.stringify({ text }) }).catch(() => {});
  showToolToast("Full transcript copied to clipboard");
});

els.btnSaveTranscript.addEventListener("click", async () => {
  const advName = resolveCurrentAdvisor().name;
  const content = state.transcript.map((m) => `- **${m.source === "user" ? "You" : advName}** (${m.time}): ${m.text}`).join("\n");
  if (!content) return;
  await api("/api/notes", { method: "POST", body: JSON.stringify({ title: `Chat with ${advName}`, content, category: "transcript" }) }).catch(() => {});
  loadNotesUI();
  showToolToast("Transcript saved to Documents/Lavisto Notes");
});

els.btnClearTranscript.addEventListener("click", () => {
  state.transcript = [];
  state.captions.clear();
  renderTranscript();
  renderCaptions();
  if (state.config?.subtitleOverlay) {
    state.lastSubtitleSent = "";
    api("/api/desktop/subtitle", { method: "POST", body: JSON.stringify({ enabled: false, speaker: "", text: "" }) }).catch(() => {});
  }
});

// Custom Photo Upload
els.avatarUpload.addEventListener("change", () => {
  const file = els.avatarUpload.files?.[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = () => {
    const img = new Image();
    img.onload = async () => {
      try {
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
      } catch (err) {
        showError(err.message || "Failed to save avatar image");
      }
    };
    img.src = reader.result;
  };
  reader.readAsDataURL(file);
});

// Apply & Reconnect Live Settings
els.btnSaveSettings.addEventListener("click", async () => {
  try {
    const prevCam = state.config.cameraDeviceId;
    const prevMic = state.config.micDeviceId;
    const updated = {
      advisorId: state.config.advisorId,
      voice: els.selectVoice.value,
      language: els.selectLang.value,
      voiceSensitivity: els.selectVoiceSensitivity?.value || "balanced",
      proactiveVision: els.toggleProactive.checked,
      pushToTalk: els.togglePtt.checked,
      wakeWord: els.inputWakeword.value.trim(),
      customPrompt: els.customPrompt.value,
      alwaysOnTop: els.toggleTopMost.checked,
      framelessFloating: els.toggleFrameless.checked,
      opacity: Number(els.sliderOpacity.value),
      autoMuteMeetings: els.toggleAutoMute.checked,
      autoConnect: els.toggleAutoConnect.checked,
      autoAppCoach: els.toggleAutoCoach ? els.toggleAutoCoach.checked : true,
      briefingEnabled: els.toggleBriefing ? els.toggleBriefing.checked : false,
      briefingTime: els.inputBriefingTime ? els.inputBriefingTime.value : "09:00",
      briefingTopics: els.inputBriefingTopics ? els.inputBriefingTopics.value.trim() : "",
      smartClipboard: !!(els.toggleSmartClipboard && els.toggleSmartClipboard.checked && state.config?.clipboardMonitorConsent),
      subtitleOverlay: els.toggleSubtitles ? els.toggleSubtitles.checked : false,
      translateTargetLang: els.selectTranslateLang ? els.selectTranslateLang.value : "",
      wellnessCoach: els.toggleWellness ? els.toggleWellness.checked : false,
      systemAudioEnabled: els.toggleSysAudio ? els.toggleSysAudio.checked : false,
      allowCamera: els.toggleAllowCam ? els.toggleAllowCam.checked : true,
      allowMicrophone: els.toggleAllowMic ? els.toggleAllowMic.checked : true,
      allowScreenCapture: els.toggleAllowScreen ? els.toggleAllowScreen.checked : true,
      allowClipboard: els.toggleAllowClipboard ? els.toggleAllowClipboard.checked : true,
      sensitiveWindowMask: els.toggleSensitiveMask ? els.toggleSensitiveMask.checked : true,
      cameraDeviceId: els.selectCamDevice.value,
      micDeviceId: els.selectMicDevice.value,
      speakerDeviceId: els.selectSpkDevice.value,
      customApprovedApps: els.inputCustomApps.value.trim(),
    };
    const res = await api("/api/config", { method: "POST", body: JSON.stringify(updated) });
    state.config = res.config;
    state.sysAudioEnabled = !!res.config.systemAudioEnabled;
    updatePrivacyUI();
    updateMediaButtons();
    syncWellnessTimer();
    await applySpeakerDevice();
    showToolToast("Settings applied!");
    const devicesChanged = prevCam !== updated.cameraDeviceId || prevMic !== updated.micDeviceId;
    if (state.isLive && !state.config.privacyPaused) {
      await stopLiveSession();
      await startLiveSession(devicesChanged);
    }
  } catch (err) {
    showError(err.message);
  }
});

// 1-Click Verified Auto-Update check (Repo-Pinned HTTPS + Ed25519 Signature + SHA-256 Checksum)
async function checkUpdates(silent = true) {
  try {
    const info = await api("/api/update/check");
    state.latestDownloadUrl = info.downloadUrl || "";
    state.latestVersion = info.latestVersion || "";
    state.latestSha256 = info.sha256 || "";
    state.latestSignature = info.signature || "";
    if (info.updateAvailable && info.signatureValid) {
      els.updateBannerText.textContent = `Lavisto v${info.latestVersion} is ready (Ed25519 + SHA-256 verified)!`;
      els.updateBanner.classList.remove("hidden");
    } else if (!silent) {
      showToolToast(`You're on the latest verified version (v${info.currentVersion})`);
    }
  } catch {
    if (!silent) showToolToast("Could not reach update server");
  }
}

els.btnCheckUpdate.addEventListener("click", () => checkUpdates(false));
els.btnDownloadUpdate.addEventListener("click", async () => {
  if (!state.latestDownloadUrl) return;
  if (!state.latestSha256 || state.latestSha256.length !== 64 || !state.latestSignature) {
    showError("Release manifest is missing a verified Ed25519 signature or SHA-256 checksum; download aborted.");
    return;
  }
  els.btnDownloadUpdate.disabled = true;
  els.btnDownloadUpdate.textContent = "Verifying...";
  try {
    const dl = await api("/api/update/verify-download", {
      method: "POST",
      body: JSON.stringify({
        downloadUrl: state.latestDownloadUrl,
        sha256: state.latestSha256,
        signature: state.latestSignature,
        version: state.latestVersion,
      }),
    });
    showToolToast(`Ed25519 + SHA-256 verified! Saved installer to Downloads`);
    await api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target: "downloads" }) }).catch(() => {});
  } catch (err) {
    showError(err.message);
  } finally {
    els.btnDownloadUpdate.disabled = false;
    els.btnDownloadUpdate.textContent = "Verify & Update";
  }
});

// API key modal
els.btnChangeKey.addEventListener("click", () => {
  els.setupError.classList.add("hidden");
  els.setupKeyInput.value = "";
  els.setupModal.classList.remove("hidden");
  els.setupKeyInput.focus();
});

els.btnCancelKey.addEventListener("click", () => els.setupModal.classList.add("hidden"));

els.btnGetKey.addEventListener("click", () => {
  api("/api/desktop/open", { method: "POST", body: JSON.stringify({ target: "https://aistudio.google.com/apikey", confirmed: true }) }).catch(() => {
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
    showError("");
    els.setupModal.classList.add("hidden");
    if (!state.config?.privacyOnboardingCompleted) {
      openFirstRunPrivacyModal();
    } else {
      await startLiveSession();
    }
  } catch (err) {
    els.setupError.textContent = err.message;
    els.setupError.classList.remove("hidden");
  } finally {
    els.btnSaveKey.disabled = false;
    els.btnSaveKey.textContent = "Verify & Start Seeing Me";
  }
});

els.toggleConfirmAIActions?.addEventListener("change", () =>
  patchPrivacyToggle("confirmAIActions", els.toggleConfirmAIActions.checked, "Ask before AI acts")
);

// =========================================================================
// Feature 1: First-Run Privacy & Sensor Consent Screen
// =========================================================================
function openFirstRunPrivacyModal() {
  if (!els.firstRunPrivacyModal) return;
  if (els.onboardCamera) els.onboardCamera.checked = !!state.config?.cameraEnabled && !!state.config?.allowCamera;
  if (els.onboardMic) els.onboardMic.checked = state.config?.allowMicrophone !== false;
  if (els.onboardScreen) els.onboardScreen.checked = false;
  if (els.onboardAutoConnect) els.onboardAutoConnect.checked = !!state.config?.autoConnect;
  if (els.onboardConfirmAI) els.onboardConfirmAI.checked = state.config?.confirmAIActions !== false;
  els.firstRunPrivacyModal.classList.remove("hidden");
}

async function saveFirstRunPrivacy(allOff = false) {
  const allowCam = allOff ? false : !!els.onboardCamera?.checked;
  const allowMic = allOff ? false : !!els.onboardMic?.checked;
  const allowScreen = allOff ? false : !!els.onboardScreen?.checked;
  const autoConn = allOff ? false : !!els.onboardAutoConnect?.checked;
  const confirmAI = allOff ? true : (els.onboardConfirmAI ? !!els.onboardConfirmAI.checked : true);
  try {
    const res = await api("/api/privacy", {
      method: "POST",
      body: JSON.stringify({
        privacyOnboardingCompleted: true,
        allowCamera: allowCam,
        cameraEnabled: allowCam,
        allowMicrophone: allowMic,
        micEnabled: allowMic,
        allowScreenCapture: allowScreen,
        autoConnect: autoConn,
        confirmAIActions: confirmAI,
      }),
    });
    if (res.config) state.config = res.config;
    state.camEnabled = allowCam;
    state.micEnabled = allowMic;
    if (els.toggleAllowCam) els.toggleAllowCam.checked = allowCam;
    if (els.toggleAllowMic) els.toggleAllowMic.checked = allowMic;
    if (els.toggleAllowScreen) els.toggleAllowScreen.checked = allowScreen;
    if (els.toggleAutoConnect) els.toggleAutoConnect.checked = autoConn;
    if (els.toggleConfirmAIActions) els.toggleConfirmAIActions.checked = confirmAI;
    els.firstRunPrivacyModal?.classList.add("hidden");
    updatePrivacyUI();
    updateMediaButtons();
    refreshMediaDevices();
    showToolToast(allOff ? "Privacy saved — all sensors OFF." : "Privacy preferences saved.");
    if (!state.hasApiKey) {
      els.setupModal.classList.remove("hidden");
    } else if (autoConn && !state.config?.privacyPaused) {
      startLiveSession();
    } else {
      setStatus("idle", "Ready · Click Go Live");
    }
  } catch (err) {
    showError(err.message);
  }
}

els.btnOnboardSave?.addEventListener("click", () => saveFirstRunPrivacy(false));
els.btnOnboardAllOff?.addEventListener("click", () => saveFirstRunPrivacy(true));

// =========================================================================
// Feature 2: "What Was Sent to Google" Live Transparency Panel
// =========================================================================
let activeSentFilter = "all";

async function loadSentLogUI(filter = activeSentFilter) {
  if (!els.sentLogList) return;
  activeSentFilter = filter || "all";
  try {
    const q = activeSentFilter === "all" ? "" : `?kind=${encodeURIComponent(activeSentFilter)}`;
    const data = await api(`/api/transparency/sent${q}`);
    const entries = Array.isArray(data.entries) ? data.entries : [];
    const counts = data.counts || {};
    if (els.sentCountsBar) {
      els.sentCountsBar.textContent = `${counts.total || 0} total · ${counts.screenshot || 0} shots · ${counts.file || 0} files · ${counts.clipboard || 0} clip`;
    }
    els.sentLogList.innerHTML = "";
    if (!entries.length) {
      els.sentLogList.innerHTML = `<div class="tiny muted">Nothing in this category has been sent to Google yet.</div>`;
      return;
    }
    for (const item of entries.slice(0, 40)) {
      const row = document.createElement("div");
      row.className = "audit-row";
      const timeStr = item.timestamp ? new Date(item.timestamp).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" }) : "";
      const redactedText = Array.isArray(item.redactedWindows) && item.redactedWindows.length
        ? ` · Blurred: ${item.redactedWindows.join(", ")}`
        : "";
      const badge = document.createElement("strong");
      badge.textContent = `[${String(item.kind || "data").toUpperCase()}] `;
      const desc = document.createElement("span");
      desc.textContent = `${item.summary || item.source || "Payload"}${redactedText}`;
      const meta = document.createElement("div");
      meta.className = "tiny muted";
      meta.textContent = `${timeStr} · ${item.destination || "Google Gemini API"}${item.userConfirmed ? " · User confirmed" : ""}`;
      row.appendChild(badge);
      row.appendChild(desc);
      row.appendChild(meta);
      els.sentLogList.appendChild(row);
    }
  } catch {
    // Non-fatal UI poll failure
  }
}

document.querySelectorAll(".sent-filter-btn").forEach((btn) => {
  btn.addEventListener("click", () => {
    document.querySelectorAll(".sent-filter-btn").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    loadSentLogUI(btn.dataset.sentFilter || "all");
  });
});
els.btnRefreshSent?.addEventListener("click", () => loadSentLogUI(activeSentFilter));
els.btnClearSent?.addEventListener("click", async () => {
  try {
    await api("/api/transparency/sent", { method: "DELETE" });
    loadSentLogUI(activeSentFilter);
    showToolToast("Cleared outbound transparency log.");
  } catch (err) {
    showError(err.message);
  }
});

// =========================================================================
// Feature 4: Paint Coaching Lesson Recaps (Steps + Before/After Pictures)
// =========================================================================
const lessonBlobUrls = new Map();

async function fetchLessonImageBlobUrl(lessonId, kind) {
  const cacheKey = `${lessonId}:${kind}`;
  if (lessonBlobUrls.has(cacheKey)) return lessonBlobUrls.get(cacheKey);
  const headers = SESSION_TOKEN ? { "X-Lavisto-Token": SESSION_TOKEN } : {};
  const res = await fetch(`/api/lessons/image?id=${encodeURIComponent(lessonId)}&kind=${encodeURIComponent(kind)}`, { headers });
  if (!res.ok) return "";
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  lessonBlobUrls.set(cacheKey, url);
  return url;
}

function updateActiveLessonUI(active) {
  const hasActive = !!active;
  els.btnLessonFinish?.classList.toggle("hidden", !hasActive);
  els.lessonActiveBanner?.classList.toggle("hidden", !hasActive);
  if (hasActive && els.lessonActiveBanner) {
    const stepCount = Array.isArray(active.steps) ? active.steps.length : 0;
    els.lessonActiveBanner.textContent = `Active Lesson: "${active.subject}" (${stepCount} step${stepCount === 1 ? "" : "s"} recorded) — click Save Recap when done!`;
  }
}

async function loadLessonsUI() {
  if (!els.lessonRecapList) return;
  try {
    const data = await api("/api/lessons");
    updateActiveLessonUI(data.active || null);
    const items = Array.isArray(data.items) ? data.items : [];
    if (els.lessonCount) els.lessonCount.textContent = `${items.length} saved`;
    els.lessonRecapList.innerHTML = "";
    if (!items.length) {
      els.lessonRecapList.innerHTML = `<div class="tiny muted">Start a Paint lesson to capture before/after pictures and coaching steps so you can practice again.</div>`;
      return;
    }
    for (const lsn of items.slice(0, 10)) {
      const card = document.createElement("div");
      card.className = "list-card";
      card.style.flexDirection = "column";
      card.style.alignItems = "stretch";
      card.style.gap = "6px";

      const head = document.createElement("div");
      head.style.display = "flex";
      head.style.justifyContent = "space-between";
      head.style.alignItems = "center";
      head.style.gap = "6px";

      const titleWrap = document.createElement("div");
      const title = document.createElement("strong");
      title.textContent = lsn.subject || "Paint Lesson";
      const sub = document.createElement("div");
      sub.className = "tiny muted";
      const stepN = Array.isArray(lsn.steps) ? lsn.steps.length : 0;
      const mins = lsn.durationSec ? `${Math.max(1, Math.round(lsn.durationSec / 60))}m` : "";
      sub.textContent = `${lsn.appName || "Paint"} · ${stepN} step${stepN === 1 ? "" : "s"}${mins ? " · " + mins : ""}`;
      titleWrap.appendChild(title);
      titleWrap.appendChild(sub);

      const actions = document.createElement("div");
      actions.className = "chip-row";
      const btnPractice = document.createElement("button");
      btnPractice.type = "button";
      btnPractice.className = "chip-btn";
      btnPractice.textContent = "Practice Again";
      btnPractice.addEventListener("click", async () => {
        if (els.lessonSubjectInput) els.lessonSubjectInput.value = lsn.subject || "";
        await startPaintLesson(lsn.subject || "Paint practice");
        try {
          await api("/api/desktop/canvas-guide", {
            method: "POST",
            body: JSON.stringify({ subject: lsn.subject || "simple drawing", durationSec: 90 }),
          });
          loadLessonsUI();
        } catch {}
      });
      const btnDel = document.createElement("button");
      btnDel.type = "button";
      btnDel.className = "chip-btn";
      btnDel.textContent = "×";
      btnDel.title = "Delete lesson recap";
      btnDel.addEventListener("click", async () => {
        await api(`/api/lessons?id=${encodeURIComponent(lsn.id)}`, { method: "DELETE" });
        loadLessonsUI();
      });
      actions.appendChild(btnPractice);
      actions.appendChild(btnDel);

      head.appendChild(titleWrap);
      head.appendChild(actions);
      card.appendChild(head);

      if (lsn.hasBefore || lsn.hasAfter) {
        const thumbs = document.createElement("div");
        thumbs.style.display = "grid";
        thumbs.style.gridTemplateColumns = "1fr 1fr";
        thumbs.style.gap = "6px";
        for (const kind of ["before", "after"]) {
          if ((kind === "before" && !lsn.hasBefore) || (kind === "after" && !lsn.hasAfter)) continue;
          const wrap = document.createElement("div");
          const lbl = document.createElement("div");
          lbl.className = "tiny muted";
          lbl.textContent = kind === "before" ? "Before" : "After";
          const img = document.createElement("img");
          img.alt = `${lsn.subject} ${kind}`;
          img.style.width = "100%";
          img.style.height = "68px";
          img.style.objectFit = "cover";
          img.style.borderRadius = "6px";
          img.style.border = "1px solid rgba(255,255,255,0.12)";
          fetchLessonImageBlobUrl(lsn.id, kind).then((u) => { if (u) img.src = u; }).catch(() => {});
          wrap.appendChild(lbl);
          wrap.appendChild(img);
          thumbs.appendChild(wrap);
        }
        card.appendChild(thumbs);
      }

      if (Array.isArray(lsn.steps) && lsn.steps.length) {
        const ol = document.createElement("ol");
        ol.className = "tiny muted";
        ol.style.margin = "2px 0 0 16px";
        ol.style.padding = "0";
        for (const st of lsn.steps.slice(0, 6)) {
          const li = document.createElement("li");
          li.textContent = st.text || "";
          ol.appendChild(li);
        }
        card.appendChild(ol);
      }
      els.lessonRecapList.appendChild(card);
    }
  } catch {
    // Non-fatal
  }
}

async function startPaintLesson(subjectOverride = "") {
  const subject = String(subjectOverride || els.lessonSubjectInput?.value || "").trim() || "Paint Practice";
  try {
    const res = await api("/api/lessons/start", {
      method: "POST",
      body: JSON.stringify({ subject }),
    });
    updateActiveLessonUI(res.lesson);
    showToolToast(`Paint lesson started: "${subject}" (before snapshot captured)`);
  } catch (err) {
    showError(err.message);
  }
}

els.btnLessonStart?.addEventListener("click", () => startPaintLesson());
els.btnLessonFinish?.addEventListener("click", async () => {
  try {
    await api("/api/lessons/finish", { method: "POST", body: JSON.stringify({}) });
    if (els.lessonSubjectInput) els.lessonSubjectInput.value = "";
    showToolToast("Saved Paint lesson recap with before & after pictures!");
    loadLessonsUI();
  } catch (err) {
    showError(err.message);
  }
});

function renderNeverWatchApps() {
  if (!els.neverWatchList) return;
  const items = Array.isArray(state.config?.neverWatchApps) ? state.config.neverWatchApps : [];
  els.neverWatchList.innerHTML = "";
  if (!items.length) {
    const empty = document.createElement("span");
    empty.className = "tiny muted";
    empty.textContent = "No custom blocked apps yet (built-in password/banking guard still active).";
    els.neverWatchList.appendChild(empty);
    return;
  }
  for (const app of items) {
    const chip = document.createElement("button");
    chip.type = "button";
    chip.className = "chip-btn";
    chip.title = `Remove "${app}" from Never Watch list`;
    chip.textContent = `${app} ×`;
    chip.addEventListener("click", () => {
      const next = items.filter((x) => x.toLowerCase() !== app.toLowerCase());
      saveNeverWatchApps(next, `Removed "${app}" from Never Watch list`);
    });
    els.neverWatchList.appendChild(chip);
  }
}

async function saveNeverWatchApps(nextList, toastMsg) {
  try {
    const res = await api("/api/privacy", {
      method: "POST",
      body: JSON.stringify({ neverWatchApps: nextList }),
    });
    if (res.config) state.config = res.config;
    renderNeverWatchApps();
    updatePrivacyUI();
    if (toastMsg) showToolToast(toastMsg);
  } catch (err) {
    showError(err.message);
  }
}

async function addNeverWatchEntry(rawVal) {
  const val = String(rawVal || "").trim();
  if (!val) return;
  const current = Array.isArray(state.config?.neverWatchApps) ? state.config.neverWatchApps : [];
  if (current.some((x) => x.toLowerCase() === val.toLowerCase())) {
    showToolToast(`"${val}" is already in Never Watch list`);
    return;
  }
  await saveNeverWatchApps([...current, val], `Never Watch enabled for "${val}"`);
}

els.btnAddNeverWatch?.addEventListener("click", async () => {
  const val = (els.inputNeverWatch?.value || "").trim();
  if (!val) return;
  if (els.inputNeverWatch) els.inputNeverWatch.value = "";
  await addNeverWatchEntry(val);
});
els.inputNeverWatch?.addEventListener("keydown", async (e) => {
  if (e.key === "Enter") {
    e.preventDefault();
    const val = (els.inputNeverWatch.value || "").trim();
    if (!val) return;
    els.inputNeverWatch.value = "";
    await addNeverWatchEntry(val);
  }
});
els.btnBlockActiveApp?.addEventListener("click", async () => {
  let app = (state.lastActiveApp || "").trim();
  if (!app) {
    try {
      const st = await api("/api/desktop/status");
      app = String(st.activeApp || st.activeWindow || "").trim();
    } catch {}
  }
  if (!app || app.toLowerCase() === "lavistoagent") {
    showToolToast("Switch to the app you want to block first, then click + Block Current App.");
    return;
  }
  await addNeverWatchEntry(app);
});

// Boot
async function boot() {
  resizeCanvas();
  requestAnimationFrame(renderAvatarLoop);

  try {
    const data = await api("/api/config");
    state.config = data.config;
    state.version = data.version || "2.8.1";
    state.advisors = data.advisors || [];
    state.hasApiKey = !!data.hasApiKey;
    state.maskedKey = data.maskedKey || "";
    state.micEnabled = data.config.micEnabled !== false && data.config.allowMicrophone !== false;
    state.camEnabled = !!data.config.cameraEnabled && data.config.allowCamera !== false;
    state.screenWatch = !!data.config.continuousScreenWatch && !!data.config.screenMonitorConsent && data.config.allowScreenCapture !== false && !data.config.privacyPaused;
    state.sysAudioEnabled = !!data.config.systemAudioEnabled;

    els.selectVoice.value = data.config.voice || "Fola";
    els.selectLang.value = data.config.language || "auto";
    if (els.selectVoiceSensitivity) els.selectVoiceSensitivity.value = data.config.voiceSensitivity || "balanced";
    els.toggleProactive.checked = data.config.proactiveVision !== false;
    els.togglePtt.checked = !!data.config.pushToTalk;
    els.inputWakeword.value = data.config.wakeWord || "";
    els.customPrompt.value = data.config.customPrompt || "";

    els.toggleTopMost.checked = !!data.config.alwaysOnTop;
    els.btnPin.classList.toggle("active", !!data.config.alwaysOnTop);
    els.toggleFrameless.checked = data.config.framelessFloating !== false;
    els.toggleCopilotTakeover.checked = !!data.config.replaceCopilot;
    els.toggleUiControl.checked = !!(data.config.allowUIControl && data.config.automationConsent);
    if (els.toggleUiControlPrivacy) els.toggleUiControlPrivacy.checked = !!(data.config.allowUIControl && data.config.automationConsent);
    if (els.toggleAutoCoach) els.toggleAutoCoach.checked = data.config.autoAppCoach !== false;
    if (els.toggleBriefing) els.toggleBriefing.checked = !!data.config.briefingEnabled;
    if (els.inputBriefingTime) els.inputBriefingTime.value = data.config.briefingTime || "09:00";
    if (els.inputBriefingTopics) els.inputBriefingTopics.value = data.config.briefingTopics || "";
    if (els.toggleSubtitles) els.toggleSubtitles.checked = !!data.config.subtitleOverlay;
    if (els.selectTranslateLang) els.selectTranslateLang.value = data.config.translateTargetLang || "";
    if (els.toggleSysAudio) els.toggleSysAudio.checked = !!data.config.systemAudioEnabled;
    if (els.toggleSmartClipboard) els.toggleSmartClipboard.checked = !!(data.config.smartClipboard && data.config.clipboardMonitorConsent);
    if (els.toggleWellness) els.toggleWellness.checked = !!data.config.wellnessCoach;
    if (els.toggleAllowCam) els.toggleAllowCam.checked = data.config.allowCamera !== false;
    if (els.toggleAllowMic) els.toggleAllowMic.checked = data.config.allowMicrophone !== false;
    if (els.toggleAllowScreen) els.toggleAllowScreen.checked = data.config.allowScreenCapture !== false;
    if (els.toggleAllowClipboard) els.toggleAllowClipboard.checked = data.config.allowClipboard !== false;
    if (els.toggleSensitiveMask) els.toggleSensitiveMask.checked = data.config.sensitiveWindowMask !== false;
    if (els.toggleConfirmAIActions) els.toggleConfirmAIActions.checked = data.config.confirmAIActions !== false;
    api("/api/desktop/copilot").then(updateCopilotPill).catch(() => {});
    els.sliderOpacity.value = String(data.config.opacity || 100);
    els.opacityVal.textContent = `${data.config.opacity || 100}%`;
    els.toggleAutoMute.checked = data.config.autoMuteMeetings !== false;
    els.toggleAutoConnect.checked = !!data.config.autoConnect;
    els.toggleAutoStart.checked = !!data.config.startWithWindows;
    if (els.toggleStartMinimized) els.toggleStartMinimized.checked = !!data.config.startMinimized;
    els.inputCustomApps.value = data.config.customApprovedApps || "";
    els.keyStatusText.textContent = state.hasApiKey ? `Connected (${state.maskedKey})` : "Not connected";
    els.versionText.textContent = `Lavisto Desktop Agent v${state.version}`;

    syncModeUI(data.config.windowMode || "floating");
    renderAdvisorCards();
    renderNeverWatchApps();
    loadAvatarPortrait();
    updatePrivacyUI();
    updateMediaButtons();
    updateLiveButton();
    renderCaptions();
    renderTranscript();
    loadWorkflowsUI();
    loadRoutinesUI();
    loadMemoryUI();
    loadRemindersUI();
    loadNotesUI();
    loadUsageUI();
    loadAuditLogUI();
    loadSentLogUI();
    loadLessonsUI();
    if (data.config.privacyOnboardingCompleted) {
      refreshMediaDevices();
    }
    syncWellnessTimer();

    state.desktopPollTimer = setInterval(pollDesktopStatus, 1500);
    state.reminderPollTimer = setInterval(pollDueReminders, 2000);
    setTimeout(() => checkUpdates(true), 4000);

    if (data.recoveryNotice) {
      showToolToast(data.recoveryNotice);
    }
    if (data.securityWarning) {
      showError(data.securityWarning);
    }

    // First-run privacy screen ALWAYS comes first before any camera, mic, screen, or live session starts
    if (!data.config.privacyOnboardingCompleted) {
      openFirstRunPrivacyModal();
      setStatus("idle", "Choose Privacy Settings");
    } else if (!state.hasApiKey) {
      if (data.securityWarning) {
        els.setupError.textContent = data.securityWarning;
        els.setupError.classList.remove("hidden");
      }
      els.setupModal.classList.remove("hidden");
    } else if (!!data.config.autoConnect && !data.config.privacyPaused) {
      startLiveSession();
    } else if (data.config.privacyPaused) {
      setStatus("idle", "Privacy Paused");
    } else {
      setStatus("idle", "Ready · Click Go Live");
    }
  } catch (err) {
    showError("Failed to initialize Lavisto Agent: " + err.message);
  }
}

boot();
