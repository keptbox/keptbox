<script setup lang="ts">
// The first screen's pictures: the computer and the phone, one screen fading into the next, light on a light page
// and dark on a dark one. Their words are the page's own (home: and gallery: in its front matter).
import { useData, withBase } from 'vitepress';
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

const { frontmatter } = useData();
const h = computed(() => frontmatter.value.home);
const said = (name: string) => (frontmatter.value.gallery ?? []).find((g: { name: string }) => g.name === name)?.text ?? '';
const steps = computed(() => [
	{ web: 'my-files', webAlt: h.value.webAlt, phone: 'phone-files', phoneAlt: said('phone-files') },
	{ web: 'photos', webAlt: said('photos'), phone: 'phone-photos', phoneAlt: h.value.android.photosAlt },
	{ web: 'my-files-grid', webAlt: said('my-files'), phone: 'phone-home', phoneAlt: h.value.phoneAlt },
	{ web: 'map', webAlt: said('map'), phone: 'phone-map', phoneAlt: said('phone-map') }
]);

const at = ref(0);
const before = ref(-1); // the one fading away, still whole under the next
const all = ref(false); // the others are fetched once the page is there
let timer: ReturnType<typeof setInterval> | undefined;

function show(i: number) {
	if (i === at.value) return;
	before.value = at.value;
	at.value = i;
}
function stop() {
	clearInterval(timer);
	timer = undefined;
}
function choose(i: number) {
	stop(); // someone who chose a screen wants to look at it
	all.value = true;
	show(i);
}
onMounted(() => {
	all.value = true;
	if (matchMedia('(prefers-reduced-motion: reduce)').matches) return; // the dots still change it
	timer = setInterval(() => document.hidden || show((at.value + 1) % steps.value.length), 5000);
});
onBeforeUnmount(stop);
const look = (i: number) => ({ now: i === at.value, before: i === before.value });
</script>

<template>
	<div class="devices">
		<div class="window">
			<div class="bar"><i /><i /><i /></div>
			<div class="screens">
				<template v-for="(s, i) in steps" :key="s.web">
					<!-- loading stands before src: made by script, a picture not shown would be fetched otherwise. -->
					<div v-if="all || i === 0" :class="['one', look(i)]" :aria-hidden="i !== at">
						<img class="on-light" loading="lazy" :src="withBase(`/shots/${s.web}.webp`)" :alt="s.webAlt" width="1920" height="1200" />
						<img class="on-dark" loading="lazy" :src="withBase(`/shots/${s.web}-dark.webp`)" :alt="s.webAlt" width="1920" height="1200" />
					</div>
				</template>
			</div>
		</div>
		<div class="phone">
			<template v-for="(s, i) in steps" :key="s.phone">
				<div v-if="all || i === 0" :class="['one', look(i)]" :aria-hidden="i !== at">
					<img class="on-light" loading="lazy" :src="withBase(`/shots/${s.phone}.webp`)" :alt="s.phoneAlt" width="540" height="1200" />
					<img class="on-dark" loading="lazy" :src="withBase(`/shots/${s.phone}-dark.webp`)" :alt="s.phoneAlt" width="540" height="1200" />
				</div>
			</template>
		</div>
		<div class="dots">
			<button v-for="(s, i) in steps" :key="s.web" type="button" :aria-label="s.webAlt" :aria-pressed="i === at" @click="choose(i)" />
		</div>
	</div>
</template>
