<script setup lang="ts">
// Screens side by side, to swipe or to go through with the arrows. They come from the page's front matter:
//   gallery: [{ name: photos, text: Every photo by day }, { name: phone-home, text: …, phone: true }]
import { useData, withBase } from 'vitepress';
import { computed, ref } from 'vue';

type Screen = { name: string; text: string; phone?: boolean };
const { frontmatter, theme } = useData();
const screens = computed<Screen[]>(() => frontmatter.value.gallery ?? []);
const strip = ref<HTMLElement>();
const at = ref(0);

function look() {
	const el = strip.value;
	if (!el) return;
	const middle = el.getBoundingClientRect().left + el.clientWidth / 2;
	const off = (c: Element) => { const r = c.getBoundingClientRect(); return Math.abs(r.left + r.width / 2 - middle); };
	at.value = [...el.children].reduce((best, c, i, all) => (off(c) < off(all[best]) ? i : best), 0);
}
function go(to: number) {
	const el = strip.value;
	const next = el?.children[(to + screens.value.length) % screens.value.length];
	if (!el || !next) return;
	const r = next.getBoundingClientRect(), box = el.getBoundingClientRect();
	const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
	el.scrollBy({ left: r.left + r.width / 2 - (box.left + box.width / 2), behavior: calm ? 'auto' : 'smooth' });
}
</script>

<template>
	<div class="gallery" role="group" :aria-label="theme.gallery.label">
		<div ref="strip" class="strip" tabindex="0" @scroll.passive="look" @keydown.left.prevent="go(at - 1)" @keydown.right.prevent="go(at + 1)">
			<figure v-for="s in screens" :key="s.name" :class="{ phone: s.phone }">
				<img class="on-light" :src="withBase(`/shots/${s.name}.webp`)" :alt="s.text" :width="s.phone ? 540 : 1920" height="1200" loading="lazy" />
				<img class="on-dark" :src="withBase(`/shots/${s.name}-dark.webp`)" :alt="s.text" :width="s.phone ? 540 : 1920" height="1200" loading="lazy" />
				<figcaption>{{ s.text }}</figcaption>
			</figure>
		</div>
		<div class="steps">
			<button type="button" :aria-label="theme.gallery.previous" @click="go(at - 1)">‹</button>
			<span>{{ at + 1 }} / {{ screens.length }}</span>
			<button type="button" :aria-label="theme.gallery.next" @click="go(at + 1)">›</button>
		</div>
	</div>
</template>
