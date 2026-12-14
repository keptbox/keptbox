<script setup lang="ts">
// The first page. Its words are in the page's front matter (home:), so each language has its own.
import { useData, withBase } from 'vitepress';
import { computed, nextTick, ref } from 'vue';
import Gallery from './Gallery.vue';
import Icon from './Icon.vue';
import Stage from './Stage.vue';

const { frontmatter } = useData();
const h = computed(() => frontmatter.value.home);
const to = (link: string) => (/^https?:/.test(link) ? link : withBase(link));
const outside = (link: string) => (/^https?:/.test(link) ? { target: '_blank', rel: 'noreferrer' } : {});
// Rows of photos behind the title, each twice, so that they can go round without an end.
const rows = [0, 6, 12, 3, 9].map((from) => [...Array(8).keys(), ...Array(8).keys()].map((i) => withBase(`/front/wall-${(from + i) % 18}.webp`)));

const playing = ref(false);
const tall = ref(false);
const film = ref<HTMLVideoElement>();
async function play() {
	tall.value = matchMedia('(max-width: 639px)').matches; // a phone gets the film made for phones
	playing.value = true;
	await nextTick();
	film.value?.play().catch(() => {}); // its own button is there if the browser wants a second tap
}

const command = `mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d`;
const copied = ref(false);
async function copy() {
	try {
		await navigator.clipboard.writeText(command);
		copied.value = true;
		setTimeout(() => (copied.value = false), 2500);
	} catch {
		// the text is there to select
	}
}
</script>

<template>
	<div class="kb-home">
		<section class="kb-hero">
			<div class="wall" aria-hidden="true">
				<div v-for="(row, i) in rows" :key="i" class="row">
					<img v-for="(src, j) in row" :key="j" :src="src" alt="" width="384" height="256" />
				</div>
			</div>
			<div class="inside">
				<p class="badge"><img :src="withBase('/logo.svg')" alt="" width="22" height="22" />{{ h.badge }}</p>
				<h1>{{ h.title }} <em>{{ h.accent }}</em></h1>
				<p class="lead">{{ h.lead }}</p>
				<div class="buttons">
					<a v-for="(a, i) in h.actions" :key="a.link" :class="['kb-button', 'big', { brand: i === 0 }]" :href="to(a.link)"><Icon :name="a.icon" />{{ a.text }}</a>
				</div>
				<Stage />
			</div>
		</section>

		<ul class="kb-facts">
			<li v-for="f in h.facts" :key="f.text"><Icon :name="f.icon" />{{ f.text }}</li>
		</ul>

		<section class="kb-part">
			<h2>{{ h.featuresTitle }}</h2>
			<div class="cards">
				<a v-for="f in h.features" :key="f.link" class="card" :href="to(f.link)">
					<span class="tile"><Icon :name="f.icon" /></span>
					<h3>{{ f.title }}</h3>
					<p>{{ f.text }}</p>
				</a>
			</div>
		</section>

		<section class="kb-part kb-film">
			<h2>{{ h.film.title }}</h2>
			<p class="under">{{ h.film.text }}</p>
			<div :class="['screen', { tall: playing && tall }]">
				<!-- Nothing of it is fetched before someone wants to see it. -->
				<video v-if="playing" ref="film" :src="withBase(tall ? '/front/film-phone.mp4' : '/front/film.mp4')" controls playsinline />
				<button v-else type="button" :aria-label="h.film.play" @click="play">
					<img :src="withBase('/front/film.jpg')" alt="" width="1280" height="720" loading="lazy" />
					<span><Icon name="play" />{{ h.film.play }}</span>
				</button>
			</div>
		</section>

		<section class="kb-part">
			<h2>{{ h.screensTitle }}</h2>
			<Gallery />
		</section>

		<section class="kb-part kb-android">
			<div>
				<h2>{{ h.android.title }}</h2>
				<p class="under">{{ h.android.text }}</p>
				<ul>
					<li v-for="p in h.android.points" :key="p"><Icon name="check" />{{ p }}</li>
				</ul>
				<div class="buttons">
					<a class="kb-button big brand" :href="h.android.apk"><Icon name="download" />{{ h.android.download }}</a>
					<a class="kb-button big" :href="to(h.android.link)">{{ h.android.how }}</a>
				</div>
				<p class="scan"><img :src="withBase('/front/android-qr.svg')" :alt="h.android.scan" width="104" height="104" loading="lazy" />{{ h.android.scan }}</p>
			</div>
			<div class="phones-two">
				<div>
					<img class="on-light" :src="withBase('/shots/phone-photos.webp')" :alt="h.android.photosAlt" width="540" height="1200" loading="lazy" />
					<img class="on-dark" :src="withBase('/shots/phone-photos-dark.webp')" :alt="h.android.photosAlt" width="540" height="1200" loading="lazy" />
				</div>
				<div>
					<img class="on-light" :src="withBase('/shots/phone-backup.webp')" :alt="h.android.backupAlt" width="540" height="1200" loading="lazy" />
					<img class="on-dark" :src="withBase('/shots/phone-backup-dark.webp')" :alt="h.android.backupAlt" width="540" height="1200" loading="lazy" />
				</div>
			</div>
		</section>

		<section class="kb-part">
			<h2>{{ h.install.title }}</h2>
			<p class="under">{{ h.install.text }}</p>
			<div class="terminal" dir="ltr">
				<div class="bar"><i /><i /><i /><button type="button" :aria-label="h.install.copy" :title="h.install.copy" @click="copy"><Icon :name="copied ? 'check' : 'copy'" /></button></div>
				<pre tabindex="0"><code>{{ command }}</code></pre>
			</div>
			<div class="cards four">
				<a v-for="w in h.install.ways" :key="w.link" class="card" :href="to(w.link)">
					<span class="tile"><Icon :name="w.icon" /></span>
					<h3>{{ w.title }}</h3>
					<p>{{ w.text }}</p>
				</a>
			</div>
		</section>

		<section class="kb-part kb-trust">
			<h2>{{ h.trust.title }}</h2>
			<p class="under">{{ h.trust.text }}</p>
			<dl>
				<div v-for="n in h.trust.numbers" :key="n.text"><dt>{{ n.number }}</dt><dd>{{ n.text }}</dd></div>
			</dl>
			<div class="feedback">
				<div><h3>{{ h.feedback.title }}</h3><p>{{ h.feedback.text }}</p></div>
				<div class="buttons">
					<a v-for="a in h.feedback.actions" :key="a.link" class="kb-button" :href="to(a.link)" v-bind="outside(a.link)"><Icon :name="a.icon" />{{ a.text }}</a>
				</div>
			</div>
			<div v-if="h.support" class="feedback support">
				<div><h3>{{ h.support.title }}</h3><p>{{ h.support.text }}</p></div>
				<div class="buttons">
					<a v-for="a in h.support.actions" :key="a.link" class="kb-button" :href="to(a.link)"><Icon :name="a.icon" />{{ a.text }}</a>
				</div>
			</div>
		</section>
	</div>
</template>
