<template>
  <div class="paper-preview">
    <div class="row" style="margin-bottom: 12px">
      <strong style="font-size: 17px">{{ paper.title }}</strong>
      <span class="badge info">{{ (paper.questions || []).length }} 题</span>
      <span class="badge">总分 {{ totalScore }}</span>
      <span class="badge">时长 {{ paper.duration_min }} 分钟</span>
      <span v-if="paper.multiple_partial" class="badge warn">多选少选得一半分</span>
    </div>

    <div v-for="(q, qi) in paper.questions || []" :key="q.id" class="card q-preview" style="padding: 14px 16px; margin-bottom: 12px">
      <div class="row" style="margin-bottom: 8px">
        <span class="q-no">{{ qi + 1 }}</span>
        <strong class="mono">{{ q.id }}</strong>
        <span class="tag">{{ typeLabel(q.type) }}</span>
        <span v-if="q.scoring === 'void'" class="badge warn">作废（原 {{ q.score }} 分）</span>
        <span v-else-if="q.scoring === 'full_credit'" class="badge warn">全员给分 {{ q.score }} 分</span>
        <span v-else class="muted">{{ q.score }} 分</span>
      </div>

      <div class="qstem-view" v-html="highlightStemHtml(q.stem)"></div>

      <!-- 单选 / 多选 -->
      <template v-if="q.type === 'single' || q.type === 'multiple'">
        <div v-for="o in q.options || []" :key="o.key" class="opt-view" :class="{ correct: isCorrect(q, o.key) }">
          <span class="opt-key-view">{{ o.key }}.</span>{{ o.text }}
          <span v-if="isCorrect(q, o.key)" class="badge ok" style="margin-left: 6px">正确答案</span>
        </div>
        <div v-if="q.type === 'multiple'" class="form-hint" style="margin-top: 6px">
          正确答案：{{ Array.isArray(q.answer) ? q.answer.join('、') : '' }}
        </div>
      </template>

      <!-- 判断 -->
      <template v-else-if="q.type === 'judge'">
        <div style="margin-top: 8px">正确答案：<strong style="color: var(--ok)">{{ q.answer ? '正确' : '错误' }}</strong></div>
      </template>

      <!-- 代码填空 -->
      <template v-else-if="q.type === 'blank'">
        <div class="muted" style="margin: 8px 0 4px">代码模板：</div>
        <pre class="code-block"><code v-html="highlightPython(q.code_template || '')"></code></pre>
        <div v-for="(b, bi) in q.blanks || []" :key="bi" class="row" style="margin-top: 4px">
          <span class="muted">第 {{ bi + 1 }} 空：</span>
          <strong>{{ (b.accept || []).join(' / ') }}</strong>
          <span v-if="b.ignore_case" class="badge">忽略大小写</span>
        </div>
        <div class="row" style="margin-top: 8px">
          <span class="muted">运行时限：{{ q.time_limit_ms || 2000 }} ms</span>
        </div>
        <template v-if="q.run_input">
          <div class="muted" style="margin-top: 6px">运行输入 stdin：</div>
          <pre class="out-block">{{ q.run_input }}</pre>
        </template>
      </template>

      <!-- 程序题 -->
      <template v-else-if="q.type === 'program'">
        <div class="row" style="margin-top: 8px">
          <span class="muted">运行时限：{{ q.time_limit_ms || 2000 }} ms</span>
        </div>
        <template v-if="(q.test_cases || []).length">
          <div class="muted" style="margin-top: 6px">测试用例：</div>
          <div v-for="(tc, ti) in q.test_cases" :key="ti" style="border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; margin-top: 6px">
            <div class="muted" style="font-size: 12px; margin-bottom: 4px">用例 {{ ti + 1 }}</div>
            <div class="tc-grid">
              <div>
                <div class="muted" style="font-size: 12px">输入 stdin：</div>
                <pre class="out-block">{{ tc.input || '（空）' }}</pre>
              </div>
              <div>
                <div class="muted" style="font-size: 12px">期望输出 stdout：</div>
                <pre class="out-block">{{ tc.output || '（空）' }}</pre>
              </div>
            </div>
          </div>
        </template>
        <template v-if="q.starter_code">
          <div class="muted" style="margin-top: 8px">初始代码模板：</div>
          <pre class="code-block"><code v-html="highlightPython(q.starter_code)"></code></pre>
        </template>
        <template v-if="q.reference">
          <div class="muted" style="margin-top: 8px">参考答案 / 评分要点：</div>
          <pre class="out-block">{{ q.reference }}</pre>
        </template>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { highlightPython, highlightStemHtml } from '../shared/highlight'

const props = defineProps<{ paper: any }>()

const totalScore = computed(() => {
  let s = 0
  for (const q of props.paper?.questions || []) if (q.scoring !== 'void') s += Number(q.score) || 0
  return Math.round(s * 100) / 100
})

function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}

function isCorrect(q: any, key: string) {
  return Array.isArray(q.answer) && q.answer.includes(key)
}
</script>

<style scoped>
.q-no { width: 24px; height: 24px; border-radius: 999px; background: var(--primary); color: #fff; font-weight: 700; font-size: 13px; display: inline-flex; align-items: center; justify-content: center; flex: none; }
.opt-view { border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; margin-top: 6px; display: flex; align-items: flex-start; gap: 4px; flex-wrap: wrap; }
.opt-view.correct { border-color: #86efac; background: #f0fdf4; }
.opt-key-view { font-weight: 600; flex: none; }
.tc-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
@media (max-width: 640px) {
  .tc-grid { grid-template-columns: 1fr; }
}
</style>
