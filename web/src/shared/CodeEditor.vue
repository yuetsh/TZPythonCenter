<template>
  <div class="code-editor-wrap">
    <Codemirror
      v-model="code"
      :placeholder="placeholder"
      :extensions="extensions"
      :indent-with-tab="true"
      :tab-size="4"
      :style="{ height, fontSize: '17px' }"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Codemirror } from 'vue-codemirror'
import { autocompletion, completeAnyWord } from '@codemirror/autocomplete'
import { python } from '@codemirror/lang-python'
import { EditorView } from '@codemirror/view'
import { pythonHintCompletion } from './codeHints'

const props = withDefaults(defineProps<{ modelValue: string; placeholder?: string; height?: string }>(), {
  placeholder: '',
  height: '300px',
})
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()

const code = computed({
  get: () => props.modelValue || '',
  set: (v: string) => emit('update:modelValue', v),
})

const lightTheme = EditorView.theme(
  {
    '&': { backgroundColor: '#ffffff', color: '#1e293b' },
    '.cm-content': { caretColor: '#7c3aed' },
    '.cm-cursor, .cm-dropCursor': { borderLeftColor: '#7c3aed' },
    '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
      backgroundColor: '#c4b5fd80',
    },
    '.cm-selectionMatch': { backgroundColor: '#ede9fe' },
    '&.cm-focused .cm-matchingBracket': { backgroundColor: '#ede9fe', outline: '1px solid #c4b5fd' },
    '.cm-activeLine': { backgroundColor: '#f8fafc' },
    '.cm-gutters': { backgroundColor: '#f8fafc', color: '#94a3b8', borderRight: '1px solid #e2e8f0' },
    '.cm-activeLineGutter': { backgroundColor: '#f1f5f9', color: '#475569' },
    '.cm-panels': { backgroundColor: '#f8fafc', color: '#1e293b' },
    '.cm-tooltip': { border: '1px solid #e2e8f0', backgroundColor: '#ffffff', color: '#1e293b' },
    '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: '#f5f3ff', color: '#6d28d9' },
    '.cm-completionDetail': { color: '#64748b' },
  },
  { dark: false },
)

const extensions = [
  python(),
  lightTheme,
  autocompletion({
    override: [pythonHintCompletion, completeAnyWord],
  }),
]
</script>

<style scoped>
.code-editor-wrap :deep(.cm-editor) {
  border-radius: 10px;
  overflow: hidden;
  text-align: left;
  border: 1px solid #e2e8f0;
}
.code-editor-wrap :deep(.cm-editor.cm-focused) {
  outline: 2px solid rgba(124, 58, 237, 0.35);
  outline-offset: 0;
  border-color: #c4b5fd;
}
.code-editor-wrap :deep(.cm-scroller) {
  font-family: Consolas, "Courier New", monospace;
  line-height: 1.55;
}
.code-editor-wrap :deep(.cm-gutters) {
  border-right: 1px solid #e2e8f0;
}
.code-editor-wrap :deep(.cm-tooltip-autocomplete) {
  min-width: 220px;
  font-family: "Microsoft YaHei", "PingFang SC", "Noto Sans CJK SC", sans-serif;
}
.code-editor-wrap :deep(.cm-tooltip-autocomplete > ul > li) {
  padding: 2px 8px;
}
.code-editor-wrap :deep(.cm-completionDetail) {
  margin-left: 12px;
  font-style: normal;
  opacity: 0.78;
}
</style>
