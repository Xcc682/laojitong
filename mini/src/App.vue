<script>
export default {}
</script>
<style>
page {
  --ink: #111827;
  --control: #0f5d46;
  --control-text: #ffffff;
  --control-fill: #0f5d46;
  --control-edge: 0 1px 2px rgba(17, 24, 39, 0.08);
  --ink-2: #374151;
  --muted: #6b7280;
  --faint: #9ca3af;
  --line: #e6e6e0;
  --line-2: #d3d3cb;
  --sep: #efefea;
  --field-border: #d3d3cb;
  --field-bg: #fafaf7;
  --paper: #ffffff;
  --bg: #f6f6f3;
  --blue: #0f5d46;
  --blue-2: #0a4534;
  --blue-soft: #edf5f2;
  --sky: #edf5f2;
  --green: #0f5d46;
  --green-soft: #edf5f2;
  --amber: #92400e;
  --amber-soft: #fef5e7;
  --red: #991b1b;
  --red-soft: #fdecec;
  --shadow: 0 1px 2px rgba(16, 41, 33, 0.03), 0 2px 6px rgba(16, 41, 33, 0.02);
  background: var(--bg);
  color: var(--ink);
  font:
    15px/1.55 -apple-system,
    BlinkMacSystemFont,
    'SF Pro Text',
    'PingFang SC',
    'Helvetica Neue',
    'Microsoft YaHei',
    sans-serif;
  font-synthesis: none;
  -webkit-font-smoothing: antialiased;
}
view,
input,
textarea,
button,
picker,
image,
text {
  box-sizing: border-box;
}
.wrap {
  max-width: 560px;
  margin: 0 auto;
  padding: 12px 14px 44px;
  min-height: calc(100vh - var(--window-top, 0px));
}
.wrap.hasbar {
  padding-bottom: calc(100px + env(safe-area-inset-bottom));
}
.row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.row.between {
  justify-content: space-between;
}
.inline {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.grow {
  flex: 1;
  min-width: 0;
}
.sub {
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--muted);
}
.strong {
  font-weight: 680;
}
.num {
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
}
.ellipsis {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.card {
  position: relative;
  background: var(--paper);
  border: 0.5px solid rgba(16, 41, 33, 0.06);
  border-radius: 16px;
  padding: 14px;
  box-shadow: var(--shadow);
}
.card + .card {
  margin-top: 9px;
}
.card.flat {
  box-shadow: none;
}
.pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  padding: 2px 9px;
  border-radius: 999px;
  background: #f3f4f6;
  border: 1px solid #e5e7eb;
  color: #4b5563;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.5;
  letter-spacing: 0.01em;
  white-space: nowrap;
}
.pill.green {
  background: #ecfdf3;
  border-color: #bbf7d0;
  color: #166534;
}
.pill.blue {
  background: #eff6ff;
  border-color: #bfdbfe;
  color: #1d4ed8;
}
.pill.slate {
  background: #262629;
  border-color: #262629;
  color: #ffffff;
}
.pill.amber {
  background: #fef3c7;
  border-color: #fde68a;
  color: #92400e;
}
.pill.red {
  background: #fff1f2;
  border-color: #fecdd3;
  color: #be123c;
}
.pill.gray {
  background: #f3f4f6;
  border-color: #e5e7eb;
  color: #4b5563;
}
.pill.solid {
  background: var(--ink);
  color: #fff;
}
.pill.light {
  background: rgba(255, 255, 255, 0.92);
  color: var(--ink);
  box-shadow: 0 2px 8px rgba(18, 33, 58, 0.12);
}
.heading {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  margin: 22px 2px 12px;
}
.heading .title {
  font-size: 21px;
  font-weight: 760;
  letter-spacing: -0.4px;
  line-height: 1.2;
}
.heading .count {
  font-size: 12.5px;
  color: var(--faint);
  font-variant-numeric: tabular-nums;
}
.section {
  font-size: 12px;
  font-weight: 650;
  letter-spacing: 0.06em;
  color: var(--faint);
  margin: 0 0 8px;
}
.divider {
  height: 1px;
  background: var(--line);
  margin: 14px 0;
}
button {
  margin: 0;
  padding: 0;
  border: 0;
  border-radius: 18px;
  background: transparent;
  color: var(--ink);
  font-family: inherit;
  font-size: 16px;
  font-weight: 650;
  line-height: 1.2;
  text-align: center;
  -webkit-tap-highlight-color: transparent;
}
button::after {
  border: none;
}
button:active {
  opacity: 0.88;
}
.btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  height: 48px;
  padding: 0 20px;
  border-radius: 13px;
  font-size: 15.5px;
  font-weight: 600;
  letter-spacing: 0.01em;
  transition:
    transform 0.18s cubic-bezier(0.22, 1, 0.36, 1),
    background 0.16s ease,
    box-shadow 0.18s ease,
    opacity 0.16s ease;
}
.btn-primary {
  color: var(--control-text);
  background: linear-gradient(180deg, #13684f 0%, #0d523d 100%);
  box-shadow: 0 4px 14px rgba(15, 93, 70, 0.2), inset 0 1px 0 rgba(255, 255, 255, 0.16);
}
.btn-primary:active {
  background: #0a4534;
  transform: scale(0.976);
  box-shadow: 0 2px 6px rgba(15, 93, 70, 0.16);
  opacity: 1;
}
.btn-ghost {
  background: #ffffff;
  border: 1px solid #d1d5db;
  color: var(--ink);
  box-shadow: 0 1px 2px rgba(17, 24, 39, 0.03);
}
.btn-ghost:active {
  background: #f3f4f6;
  transform: scale(0.986);
  opacity: 1;
}
.btn-soft {
  background: var(--blue-soft);
  color: var(--blue);
  box-shadow: none;
  font-weight: 650;
}
.btn[disabled] {
  opacity: 0.48;
  box-shadow: none;
  transform: none;
}
.btn-primary[disabled] {
  background: #e5e7eb;
  color: #9ca3af;
  opacity: 1;
}
.textBtn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  min-height: 44px;
  padding: 0 12px;
  margin: 0;
  font-size: 13.5px;
  font-weight: 620;
  line-height: 1.2;
  color: var(--blue);
  background: transparent;
  border: 0;
  box-shadow: none;
  border-radius: 12px;
  -webkit-tap-highlight-color: transparent;
}
.textBtn::after {
  border: 0;
}
.link {
  color: var(--blue);
  font-weight: 620;
  font-size: 13.5px;
}
.alert {
  margin: 10px 0;
  padding: 11px 14px;
  border-radius: 14px;
  background: var(--red-soft);
  border: 1px solid #e7c3bd;
  color: #8c3127;
  font-size: 13.5px;
  line-height: 1.5;
}
.notice {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 15px;
  border-radius: 16px;
  font-size: 13.5px;
  line-height: 1.5;
  background: var(--amber-soft);
  border: 1px solid #e6ccad;
  color: #864619;
}
.notice.blue {
  background: var(--blue-soft);
  border-color: #cfe0da;
  color: #0f5d46;
}
.notice.green {
  background: var(--green-soft);
  border-color: #cfe0da;
  color: #0f5d46;
}
.notice.faint {
  background: #f4f5f6;
  border-color: #e5e7eb;
  color: var(--ink-2);
}
.empty {
  padding: 42px 16px 46px;
  text-align: center;
  color: var(--muted);
  font-size: 13.5px;
}
.empty .em-icon {
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  margin: 0 auto 12px;
  border-radius: 14px;
  background: #f4f5f6;
  color: #6b7280;
}
.empty .em-title {
  display: block;
  font-size: 15px;
  font-weight: 650;
  color: var(--ink-2);
  margin-bottom: 4px;
}
input,
textarea {
  width: 100%;
  margin: 0;
  padding: 11px 13px;
  background: var(--field-bg);
  border: 1.5px solid var(--field-border);
  border-radius: 14px;
  color: var(--ink);
  font-size: 15px;
  line-height: 1.5;
}
input:focus,
textarea:focus {
  outline: none;
  border-color: var(--control);
  background: #ffffff;
  box-shadow: 0 0 0 3px rgba(15, 93, 70, 0.12);
}
input {
  height: 46px;
}
textarea {
  min-height: 112px;
  line-height: 1.6;
}
.placeholder {
  color: #64706d;
}
/* 全局修正 iconfont 在 iOS 微信里垂直偏心问题 */
.uni-icons {
  display: inline-flex !important;
  align-items: center !important;
  justify-content: center !important;
  line-height: 1 !important;
  vertical-align: middle !important;
}
/* 内容首帧可见，弹簧减速动效结束后释放 transform，保留卡片按压反馈。 */
.fade-up { animation: fadeUp .32s cubic-bezier(.22,1,.36,1) both; }
@keyframes fadeUp {
  from { opacity:.62; transform:translateY(8px); }
  to { opacity:1; transform:none; }
}
.revealProgress {
  transform-origin:left center;
  animation: revealProgress .56s cubic-bezier(.22,1,.36,1) both;
}
@keyframes revealProgress {
  from { transform:scaleX(0); }
  to { transform:scaleX(1); }
}
@keyframes pop {
  0% {
    transform: scale(0.86);
    opacity: 0;
  }
  100% {
    transform: scale(1);
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .fade-up, .revealProgress {
    transition: none !important;
    animation: none;
  }
}
/* 底部操作栏 */
.actionbar {
  position: fixed;
  z-index: 21;
  left: 0;
  right: 0;
  bottom: 0;
  padding: 10px 18px calc(10px + env(safe-area-inset-bottom));
  background: rgba(255, 255, 255, 0.96);
  -webkit-backdrop-filter: blur(16px);
  backdrop-filter: blur(16px);
  border-top: 1px solid rgba(27, 38, 33, 0.07);
  box-shadow: 0 -12px 30px rgba(21, 63, 52, 0.08);
}
.actionbar-inner {
  max-width: 560px;
  margin: 0 auto;
  display: flex;
  align-items: center;
  gap: 10px;
}
.actionbar-inner .btn {
  flex: 1;
}
.actionbar .side-btn {
  display:flex;
  align-items:center;
  justify-content:center;
  line-height:1.2;
  white-space:nowrap;
  margin:0;
  flex: 0 0 auto;
  width: auto;
  height: 52px;
  padding: 0 17px;
  border-radius: 18px;
  background: rgba(255,255,255,.64);
  box-shadow: inset 0 1px 0 #fff, 0 2px 8px rgba(42,37,32,.08);
  border: 1px solid rgba(27, 38, 33, 0.05);
  color: var(--ink);
  font-size: 14px;
  font-weight: 650;
  transition:
    transform 0.16s ease,
    background 0.16s ease;
}
.actionbar .side-btn:active {
  background: rgba(27, 38, 33, 0.1);
  transform: scale(0.982);
  opacity: 1;
}
.sk {
  border-radius: 20px;
  background: #eae5da;
  animation: skPulse 1.3s ease-in-out infinite;
}
@keyframes skPulse {
  0%,
  100% {
    opacity: 0.62;
  }
  50% {
    opacity: 1;
  }
}
.homeSkeleton,
.skPage {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 4px;
}
.skTop {
  width: 62%;
  height: 42px;
  border-radius: 14px;
}
.skHero,
.skCover {
  height: 204px;
  border-radius: 26px;
}
.skLine {
  width: 46%;
  height: 26px;
  border-radius: 10px;
  margin-top: 6px;
}
.skSearch {
  height: 46px;
  border-radius: 15px;
}
.skCard {
  height: 116px;
}
.skBlock {
  height: 156px;
  border-radius: 22px;
}
@media (prefers-reduced-motion: reduce) {
  .sk {
    animation: none;
    opacity: 0.8;
  }
}
.bar-note {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--ink-2);
  font-size: 14px;
  font-weight: 600;
  min-height: 44px;
}
/* 悬浮控件保留实色回退，减少透明度时关闭背景采样。 */
@supports ((backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px))) {
  .actionbar {
    background: rgba(255, 255, 255, 0.9);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
    backdrop-filter: blur(18px) saturate(140%);
    border-top-color: #e5e7eb;
    box-shadow: 0 -2px 12px rgba(17, 24, 39, 0.04);
  }
}
@media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
  .actionbar {
    background: #ffffff;
    -webkit-backdrop-filter: none;
    backdrop-filter: none;
  }
}
/* #ifdef H5 */
uni-input:focus-within,uni-textarea:focus-within {
 border-color:var(--control);box-shadow:0 0 0 3px rgba(6,116,88,.16);
}
uni-button:focus-visible,[tabindex="0"]:focus-visible {outline:2px solid var(--control);outline-offset:2px}
input,textarea {caret-color:var(--control)}
uni-button,[tabindex="0"] {scroll-margin-block:60px 98px}
.sheetPanel uni-button {scroll-margin-block:10px}
/* #endif */
@media (prefers-reduced-motion: reduce) {
 .btn,.actionbar .side-btn {transition:none}
 .btn:active,.actionbar .side-btn:active {transform:none}
}
</style>
