<script setup>
import { useData, withBase } from "vitepress";
import { computed, onMounted, onUnmounted, ref } from "vue";

const props = defineProps({
  src: { type: String, required: true },
  title: { type: String, required: true },
  height: { type: Number, default: 640 },
});

const { isDark, lang } = useData();
const MOTION_KEY = "archify-motion";

// Vue hydration leaves SSR attribute values in place, so the theme query is
// only added on the client; otherwise a dark-mode visitor would get the
// server's light diagram until the next appearance toggle.
const mounted = ref(false);
const motion = ref(true);
const expanded = ref(false);
const frameKey = ref(0);

const zh = computed(() => lang.value.startsWith("zh"));
const labels = computed(() =>
  zh.value
    ? {
        pause: "动效：开",
        play: "动效：关",
        expand: "页内放大",
        open: "新窗口打开",
        close: "关闭",
        hint: "滚轮缩放 · 拖动平移 · 双击节点钻取",
      }
    : {
        pause: "Motion: on",
        play: "Motion: off",
        expand: "Expand",
        open: "Open in new tab",
        close: "Close",
        hint: "Scroll to zoom · drag to pan · double-click a node to drill down",
      },
);

// The generated diagram reads this key on load. Writing it before the iframe
// mounts makes the embedded copy start in Live instead of the default Still.
onMounted(() => {
  try {
    const stored = localStorage.getItem(MOTION_KEY);
    if (stored === "still") {
      motion.value = false;
    } else {
      motion.value = true;
      if (!stored) localStorage.setItem(MOTION_KEY, "live");
    }
  } catch (_) {
    // localStorage can be blocked; the diagram still renders in Still.
  }
  mounted.value = true;
  window.addEventListener("keydown", onKeydown);
});

onUnmounted(() => {
  window.removeEventListener("keydown", onKeydown);
  document.body.style.overflow = "";
});

function onKeydown(event) {
  if (event.key === "Escape" && expanded.value) closeExpanded();
}

const themeQuery = computed(() =>
  mounted.value ? `theme=${isDark.value ? "dark" : "light"}` : "",
);
const frameSrc = computed(() =>
  mounted.value
    ? `${withBase(props.src)}?embed=1&${themeQuery.value}`
    : undefined,
);
const openSrc = computed(
  () => withBase(props.src) + (themeQuery.value ? `?${themeQuery.value}` : ""),
);

// Archify's embed mode deliberately pauses ambient flow so proof cards stay
// still. Our page is the reader, not a proof card: strip that mode after load,
// keep the embed chrome hidden with our own CSS, and resume the motion
// governor so the diagram actually plays.
const EMBED_OVERRIDE_CSS = `
html body{min-height:0!important;padding:0!important;overflow:hidden!important;background:var(--bg)!important;background-image:none!important}
.toolbar,.header,.cards,.diagram-nav,.overview-map,.focus-chip,.route-probe,.semantic-lens,.diagram-guide,.node-finder,.node-outline,.page-feedback,.semantic-lens-overlay,.relationship-hit-overlay,.relationship-pulse-overlay{display:none!important}
.container{max-width:none!important}
.diagram-container{padding:.5rem!important;border:0!important;border-radius:0!important;box-shadow:none!important;overflow:hidden!important}
.diagram-container>svg{min-width:0!important}
.diagram-container::before{opacity:0!important}
`;

function onFrameLoad(event) {
  if (!motion.value) return;
  const frame = event.target;
  try {
    const doc = frame.contentDocument;
    const win = frame.contentWindow;
    if (!doc || !win || !win.Archify || !win.Archify.motionGovernor) return;
    doc.documentElement.removeAttribute("data-embed");
    let style = doc.getElementById("kite-embed-override");
    if (!style) {
      style = doc.createElement("style");
      style.id = "kite-embed-override";
      doc.head.appendChild(style);
    }
    style.textContent = EMBED_OVERRIDE_CSS;
    win.Archify.motionGovernor.setMode("live", { persist: false });
  } catch (_) {
    // If the frame is cross-origin or the viewer API changed, keep the
    // embedded still rendering rather than breaking the page.
  }
}

function toggleMotion() {
  motion.value = !motion.value;
  try {
    localStorage.setItem(MOTION_KEY, motion.value ? "live" : "still");
  } catch (_) {
    // Ignore blocked storage; the remount still applies the new state when
    // the key is writable, otherwise the diagram keeps its previous mode.
  }
  frameKey.value += 1;
}

function openExpanded() {
  expanded.value = true;
  document.body.style.overflow = "hidden";
}

function closeExpanded() {
  expanded.value = false;
  document.body.style.overflow = "";
}
</script>

<template>
  <figure class="kite-diagram-frame">
    <div class="kite-diagram-bar">
      <div class="kite-diagram-title">
        <span>{{ title }}</span>
        <small>{{ labels.hint }}</small>
      </div>
      <div class="kite-diagram-actions">
        <button
          type="button"
          class="kite-diagram-button"
          :aria-pressed="motion"
          @click="toggleMotion"
        >
          {{ motion ? labels.pause : labels.play }}
        </button>
        <button
          type="button"
          class="kite-diagram-button"
          @click="openExpanded"
        >
          {{ labels.expand }}
        </button>
        <a :href="openSrc" target="_blank" rel="noopener">
          {{ labels.open }} ↗
        </a>
      </div>
    </div>
    <iframe
      :key="frameKey"
      :src="frameSrc"
      :title="title"
      :style="{ height: `${height}px` }"
      loading="lazy"
      @load="onFrameLoad"
    />
  </figure>

  <Teleport to="body">
    <div
      v-if="expanded"
      class="kite-diagram-modal"
      role="dialog"
      aria-modal="true"
      :aria-label="title"
      @click.self="closeExpanded"
    >
      <div class="kite-diagram-dialog">
        <div class="kite-diagram-dialog-bar">
          <span>{{ title }}</span>
          <button type="button" @click="closeExpanded">
            {{ labels.close }} ✕
          </button>
        </div>
        <iframe
          :key="`modal-${frameKey}`"
          :src="frameSrc"
          :title="title"
          @load="onFrameLoad"
        />
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.kite-diagram-frame {
  margin: 16px 0 30px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  overflow: hidden;
  background: var(--vp-c-bg-soft);
  box-shadow: 0 1px 2px rgba(23, 32, 43, 0.04);
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.kite-diagram-frame:hover {
  border-color: var(--vp-c-brand-1);
  box-shadow: 0 10px 30px rgba(23, 105, 224, 0.07);
}

.kite-diagram-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--vp-c-divider);
  background: linear-gradient(180deg, var(--vp-c-bg-alt), transparent);
}

.kite-diagram-title {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding-left: 11px;
  color: var(--vp-c-text-1);
  font-size: 13px;
  font-weight: 600;
}

.kite-diagram-title::before {
  position: absolute;
  inset: 4px auto 4px 0;
  width: 2px;
  border-radius: 2px;
  background: var(--vp-c-brand-1);
  content: "";
}

.kite-diagram-title small {
  color: var(--vp-c-text-3);
  font-size: 11px;
  font-weight: 400;
}

.kite-diagram-actions {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 6px;
}

.kite-diagram-actions a,
.kite-diagram-button {
  padding: 3px 9px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 999px;
  background: var(--vp-c-bg);
  color: var(--vp-c-text-2);
  font-size: 12px;
  line-height: 20px;
  text-decoration: none;
  cursor: pointer;
}

.kite-diagram-actions a:hover,
.kite-diagram-button:hover {
  border-color: var(--vp-c-brand-1);
  color: var(--vp-c-brand-1);
}

.kite-diagram-frame iframe {
  display: block;
  width: 100%;
  border: 0;
  background: var(--vp-c-bg-soft);
}

.kite-diagram-modal {
  position: fixed;
  inset: 0;
  z-index: 100;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 3vh 3vw;
  background: rgba(0, 0, 0, 0.62);
  backdrop-filter: blur(4px);
}

.kite-diagram-dialog {
  display: flex;
  flex-direction: column;
  width: 94vw;
  height: 92vh;
  overflow: hidden;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg);
  box-shadow: 0 24px 80px rgba(0, 0, 0, 0.35);
}

.kite-diagram-dialog-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--vp-c-divider);
  color: var(--vp-c-text-1);
  font-size: 14px;
  font-weight: 600;
}

.kite-diagram-dialog-bar button {
  padding: 4px 10px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 999px;
  background: var(--vp-c-bg-soft);
  color: var(--vp-c-text-2);
  font-size: 12px;
  cursor: pointer;
}

.kite-diagram-dialog iframe {
  flex: 1;
  width: 100%;
  border: 0;
}

@media (max-width: 640px) {
  .kite-diagram-frame {
    margin: 12px 0 24px;
    border-radius: 10px;
  }

  .kite-diagram-bar {
    align-items: flex-start;
    flex-direction: column;
  }

  .kite-diagram-actions {
    flex-wrap: wrap;
  }
}
</style>
