<script setup lang="ts">
// A few words to pass on, to change as one likes. The buttons are plain links: nothing is asked of those services before the click.
import { useData } from 'vitepress';
import { computed, onMounted, ref } from 'vue';
import Icon from './Icon.vue';

const { frontmatter, lang } = useData();
const words = computed(() => frontmatter.value.share);
const text = ref(String(words.value.text).trim());
const address = computed(() => `https://keptbox.github.io/keptbox/${lang.value === 'en' ? '' : `${lang.value}/`}`);
const both = computed(() => `${text.value.trim()}\n${address.value}`);
const places = computed(() => {
	const [t, a, b, title] = [text.value.trim(), address.value, both.value, words.value.title].map(encodeURIComponent);
	return [
		{ name: 'WhatsApp', link: `https://wa.me/?text=${b}` },
		{ name: 'Telegram', link: `https://t.me/share/url?url=${a}&text=${t}` },
		{ name: 'X', link: `https://x.com/intent/post?text=${t}&url=${a}` },
		{ name: 'Reddit', link: `https://www.reddit.com/submit?url=${a}&title=${title}` },
		{ name: 'Bluesky', link: `https://bsky.app/intent/compose?text=${b}` },
		{ name: 'Facebook', link: `https://www.facebook.com/sharer/sharer.php?u=${a}` },
		{ name: 'LinkedIn', link: `https://www.linkedin.com/sharing/share-offsite/?url=${a}` },
		{ name: words.value.mail, link: `mailto:?subject=${title}&body=${b}` }
	];
});

const copied = ref(false);
async function copy() {
	try {
		await navigator.clipboard.writeText(both.value);
		copied.value = true;
		setTimeout(() => (copied.value = false), 3000);
	} catch {
		// the text is there to select
	}
}
// A phone's own list of apps, where the browser has it.
const own = ref(false);
onMounted(() => (own.value = typeof navigator.share === 'function'));
const share = () => navigator.share({ title: words.value.title, text: text.value.trim(), url: address.value }).catch(() => {}); // closed without choosing
</script>

<template>
	<div class="ask-ai share">
		<textarea v-model="text" rows="3" :aria-label="words.label" />
		<p class="address">{{ address }}</p>
		<div class="buttons">
			<button v-if="own" type="button" class="kb-button brand" @click="share"><Icon name="share-2" />{{ words.share }}</button>
			<button type="button" class="kb-button" :class="{ brand: !own }" @click="copy"><Icon :name="copied ? 'check' : 'copy'" />{{ copied ? words.copied : words.copy }}</button>
			<a v-for="p in places" :key="p.name" class="kb-button" :href="p.link" target="_blank" rel="noreferrer">{{ p.name }}</a>
		</div>
	</div>
</template>
