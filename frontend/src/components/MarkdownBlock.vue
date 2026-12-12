<script setup lang="ts">
import { computed } from 'vue'
import { marked } from 'marked'
import DOMPurify from 'dompurify'

const props = defineProps<{ text: string }>()
const html = computed(() => DOMPurify.sanitize(marked.parse(props.text, { async: false, gfm: true }), {
  USE_PROFILES: { html: true },
  FORBID_TAGS: ['style', 'form', 'input', 'button', 'img'],
  FORBID_ATTR: ['style'],
}))
</script>

<template>
  <div class="markdown" v-html="html"></div>
</template>
