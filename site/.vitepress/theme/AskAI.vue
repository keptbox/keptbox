<script setup lang="ts">
// Hands the installation to an AI assistant: the question is copied, and the assistant's page opened with it where that works.
// Nothing is asked of those services before the click.
import { useData } from 'vitepress';
import { ref } from 'vue';
import Icon from './Icon.vue';

const { frontmatter } = useData();
const assistants = [
	{ name: 'ChatGPT', link: 'https://chatgpt.com/?q=' },
	{ name: 'Claude', link: 'https://claude.ai/new?q=' },
	{ name: 'Gemini', link: 'https://gemini.google.com/app' }
];
const copied = ref(false);
const question = () => String(frontmatter.value.ai.question).trim();
const address = (link: string) => (link.endsWith('=') ? link + encodeURIComponent(question()) : link);

async function copy() {
	try {
		await navigator.clipboard.writeText(question());
		copied.value = true;
		setTimeout(() => (copied.value = false), 4000);
	} catch {
		// No clipboard (an old browser, or no permission): the text is there to select.
	}
}
</script>

<template>
	<div class="ask-ai">
		<pre>{{ question() }}</pre>
		<div class="buttons">
			<button type="button" class="kb-button brand" @click="copy"><Icon :name="copied ? 'check' : 'copy'" />{{ copied ? frontmatter.ai.copied : frontmatter.ai.copy }}</button>
			<a v-for="a in assistants" :key="a.name" class="kb-button" :href="address(a.link)" target="_blank" rel="noreferrer" @click="copy">{{ a.name }}</a>
		</div>
		<p class="hint" role="status">{{ copied ? frontmatter.ai.paste : '' }}</p>
	</div>
</template>
