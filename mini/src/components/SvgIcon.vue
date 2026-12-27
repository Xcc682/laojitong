<script setup>
import { computed } from 'vue'
const props = defineProps({
  name: { type: String, required: true },
  size: { type: [Number, String], default: 17 },
  color: { type: String, default: '#0f5d46' },
})
const paths = {
  list: '<line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><circle cx="4" cy="6" r="1" fill="currentColor" stroke="none"/><circle cx="4" cy="12" r="1" fill="currentColor" stroke="none"/><circle cx="4" cy="18" r="1" fill="currentColor" stroke="none"/>',
  check: '<circle cx="12" cy="12" r="9"/><path d="m8.5 12.2 2.3 2.3 4.7-4.8"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 16v-4"/><circle cx="12" cy="8.2" r="0.6" fill="currentColor"/>',
  calendar: '<rect x="3" y="4" width="18" height="17" rx="2.5"/><path d="M16 2v4M8 2v4M3 10h18"/>',
  review: '<rect x="4" y="4" width="16" height="16" rx="2.5"/><path d="m8.5 12.2 2.3 2.3 4.7-4.8"/>',
  flag: '<path d="M5 21V4m0 0h11l-2.2 4L16 12H5"/>',
  scan: '<path d="M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2M21 17v2a2 2 0 0 1-2 2h-2M7 21H5a2 2 0 0 1-2-2v-2"/><line x1="7" y1="12" x2="17" y2="12"/>',
  code: '<rect x="3" y="6" width="18" height="12" rx="2.5"/><path d="M7 12h.01M10.3 12h.01M13.7 12h.01M17 12h.01"/>',
  person: '<circle cx="12" cy="8" r="3.6"/><path d="M5 19.5a7 7 0 0 1 14 0"/>',
  home: '<path d="m3 10.5 9-7 9 7"/><path d="M5.5 9.5V19a1.5 1.5 0 0 0 1.5 1.5h10A1.5 1.5 0 0 0 18.5 19V9.5"/>',
  auth: '<path d="M12 3 4.5 6.2V12c0 4.6 3.2 7.8 7.5 9 4.3-1.2 7.5-4.4 7.5-9V6.2L12 3Z"/><path d="m9 12 2.1 2.1 4-4"/>',
  staff: '<circle cx="9.5" cy="8.5" r="3"/><path d="M3.5 19a6 6 0 0 1 12 0"/><circle cx="17" cy="9.5" r="2.2"/><path d="M17.2 14.2a4.8 4.8 0 0 1 3.3 4.5"/>',
  locked: '<rect x="5" y="10.5" width="14" height="10" rx="2"/><path d="M8 10.5V7.8a4 4 0 0 1 8 0v2.7"/>',
  alert: '<path d="M12 9v4"/><circle cx="12" cy="16.8" r="0.6" fill="currentColor"/><path d="M10.3 3.9 2.6 17.3A2 2 0 0 0 4.3 20h15.4a2 2 0 0 0 1.7-2.7L13.7 3.9a2 2 0 0 0-3.4 0Z"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7.5V12l3 2"/>',
  location: '<path d="M19 10c0 5-7 10-7 10S5 15 5 10a7 7 0 0 1 14 0Z"/><circle cx="12" cy="10" r="2.5"/>',
  camera: '<path d="M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2z"/><circle cx="12" cy="13" r="4"/>',
  chart: '<path d="M4 19h16"/><path d="M7.5 15v-4"/><path d="M12 15V6.5"/><path d="M16.5 15v-6.5"/>',
  award: '<circle cx="12" cy="9.5" r="5"/><path d="M9.5 14 8.5 20l3.5-2 3.5 2-1-6"/>',
  copy: '<rect x="9" y="9" width="10" height="10" rx="2"/><path d="M6 15H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v1"/>',
  compass: '<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5 5-2Z"/>',
}
const src = computed(() => {
  const inner = (paths[props.name] || paths.info).replace(/currentColor/g, props.color)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="${props.color}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${inner}</svg>`
  return 'data:image/svg+xml,' + encodeURIComponent(svg)
})
const px = computed(() => Number(props.size) + 'px')
</script>
<template>
  <image class="svgIc" :src="src" mode="aspectFit" :style="{ width: px, height: px }" />
</template>
<style>
.svgIc { display: block; flex: none; }
</style>
