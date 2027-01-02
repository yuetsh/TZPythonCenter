<template>
  <div>
    <div class="panel">
      <div class="panel-title-row">
        <h3>{{ form.id ? '编辑试卷' : '新建试卷' }}</h3>
        <div class="actions">
          <n-button :disabled="saving" @click="emit('cancel')">返回列表</n-button>
          <n-button type="primary" :disabled="saving" :loading="saving" @click="savePaper">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
        </div>
      </div>
      <div v-if="form.id" class="form-hint">保存将生成新版本并关闭答案发布。已有场次继续使用原卷。</div>
      <div v-if="loading" class="empty">加载中…</div>
      <template v-else>
        <n-alert v-if="editError" type="error" :bordered="false" style="margin-bottom: 12px">{{ editError }}</n-alert>
        <div class="form-row">
          <label>试卷标题</label>
          <div class="ctl"><n-input v-model:value="form.title" placeholder="如：2026 学年第一学期 Python 技能测试" :maxlength="120" /></div>
        </div>
        <div class="form-row">
          <label>考试时长（分钟）</label>
          <div class="ctl" style="display: flex; gap: 16px; align-items: center; flex-wrap: wrap">
            <n-input-number v-model:value="form.duration_min" :min="1" :max="600" style="width: 130px" />
            <n-checkbox v-model:checked="form.multiple_partial">多选题少选得一半分（错选 0 分）</n-checkbox>
          </div>
        </div>
      </template>
    </div>

    <template v-if="!loading">
      <div v-for="(q, qi) in form.questions" :key="q._key" class="panel q-edit">
        <div class="panel-title-row">
          <div class="row">
            <strong>第 {{ qi + 1 }} 题</strong>
            <span class="tag">{{ typeLabel(q.type) }}</span>
          </div>
          <div class="actions">
            <n-button size="small" :disabled="qi === 0" @click="moveQ(qi, -1)">上移</n-button>
            <n-button size="small" :disabled="qi === form.questions.length - 1" @click="moveQ(qi, 1)">下移</n-button>
            <n-button size="small" type="error" secondary @click="removeQ(qi)">删除</n-button>
          </div>
        </div>

        <div class="form-row">
          <label>题号 / 类型 / 分值</label>
          <div class="ctl row">
            <n-input v-model:value="q.id" placeholder="题号" style="width: 110px" />
            <n-select :value="q.type" :options="typeOptions" style="width: 140px" @update:value="(v: string) => changeQType(q, v)" />
            <n-input-number v-model:value="q.score" :min="0.5" :step="0.5" style="width: 120px" />
            <span class="muted">分</span>
            <span class="scoring-label">争议题处理</span>
            <n-select v-model:value="q.scoring" class="scoring-select" :options="scoringOptions" style="width: 140px" />
          </div>
        </div>
        <n-alert v-if="q.scoring" type="warning" :bordered="false" style="margin-bottom: 12px">
          {{ q.scoring === 'void' ? `本题作废，试卷满分扣除 ${q.score} 分，其他题分值不变。` : `所有交卷学生本题均得 ${q.score} 分，包括本题未作答的学生。` }}
          保留原题和作答，可恢复正常判分。
        </n-alert>

        <div class="form-row" style="align-items: flex-start">
          <label style="padding-top: 6px">题干（富文本）</label>
          <div class="ctl"><RichEditor v-model="q.stem" /></div>
        </div>

        <!-- 单选 / 多选 -->
        <template v-if="q.type === 'single' || q.type === 'multiple'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">选项（勾选正确答案）</label>
            <div class="ctl stack">
              <div v-for="(o, oi) in q.options" :key="oi" class="opt-row">
                <n-radio
                  v-if="q.type === 'single'"
                  :checked="Array.isArray(q.answer) && q.answer[0] === o.key"
                  @update:checked="(v: boolean) => v && (q.answer = [o.key])"
                />
                <n-checkbox
                  v-else
                  :checked="Array.isArray(q.answer) && q.answer.includes(o.key)"
                  @update:checked="(v: boolean) => toggleMultiple(q, o.key, v)"
                />
                <n-input class="opt-key" :value="o.key" size="small" style="width: 70px" placeholder="A" @update:value="(v: string) => changeOptionKey(q, oi, v)" />
                <n-input class="opt-text" v-model:value="o.text" placeholder="选项内容" />
                <n-button size="small" type="error" secondary @click="removeOption(q, oi)">删</n-button>
              </div>
              <div>
                <n-button size="small" @click="addOption(q)">+ 添加选项</n-button>
                <span class="form-hint" style="margin-left: 8px">已选答案：{{ Array.isArray(q.answer) && q.answer.length ? q.answer.join('、') : '未选' }}</span>
              </div>
            </div>
          </div>
        </template>

        <!-- 判断 -->
        <template v-else-if="q.type === 'judge'">
          <div class="form-row">
            <label>正确答案</label>
            <div class="ctl" style="max-width: 200px">
              <n-radio-group v-model:value="q.answer">
                <n-radio :value="true">正确</n-radio>
                <n-radio :value="false">错误</n-radio>
              </n-radio-group>
            </div>
          </div>
        </template>

        <!-- 代码填空 -->
        <template v-else-if="q.type === 'blank'">
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">代码模板</label>
            <div class="ctl">
              <CodeEditor v-model="q.code_template" placeholder="填写 Python 代码，用 {{1}}、{{2}} 表示第 1、2 空，例如：print({{1}})" height="180px" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">填空答案</label>
            <div class="ctl stack">
              <div v-for="(b, bi) in q.blanks" :key="bi" class="opt-row">
                <span class="muted" style="width: 56px; flex: none">第 {{ bi + 1 }} 空</span>
                <n-input class="opt-text" :value="acceptText(b)" placeholder="可接受答案，多个用 | 分隔，如：2 | 二" @update:value="(v: string) => onAcceptInput(b, v)" />
                <n-checkbox v-model:checked="b.ignore_case" style="flex: none">忽略大小写</n-checkbox>
                <n-button size="small" type="error" secondary @click="q.blanks.splice(bi, 1)">删</n-button>
              </div>
              <div><n-button size="small" @click="addBlank(q)">+ 添加空</n-button></div>
            </div>
          </div>
          <div class="form-row">
            <label>运行时限（毫秒）</label>
            <div class="ctl" style="max-width: 200px">
              <n-input-number v-model:value="q.time_limit_ms" :min="100" :max="10000" :step="100" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">运行输入 stdin</label>
            <div class="ctl"><n-input v-model:value="q.run_input" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="运行代码模板时提供给 input() 的输入，可留空" style="font-family: Consolas, monospace" /></div>
          </div>
        </template>

        <!-- 程序题 -->
        <template v-else-if="q.type === 'program'">
          <div class="form-row">
            <label>运行时限（毫秒）</label>
            <div class="ctl" style="max-width: 200px">
              <n-input-number v-model:value="q.time_limit_ms" :min="100" :max="10000" :step="100" />
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">测试用例</label>
            <div class="ctl stack">
              <div v-for="(tc, ti) in q.test_cases" :key="ti" style="border: 1px solid var(--line); border-radius: 8px; padding: 10px; background: #fafafa">
                <div class="row" style="margin-bottom: 6px">
                  <span class="muted" style="font-size: 13px">用例 {{ ti + 1 }}</span>
                  <span style="flex: 1"></span>
                  <n-button size="small" type="error" secondary @click="q.test_cases.splice(ti, 1)">删</n-button>
                </div>
                <div class="tc-grid">
                  <div>
                    <div class="muted" style="font-size: 12px; margin-bottom: 3px">输入 stdin</div>
                    <n-input v-model:value="tc.input" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="运行时提供给 input() 的输入，可为空" style="font-family: Consolas, monospace" />
                  </div>
                  <div>
                    <div class="muted" style="font-size: 12px; margin-bottom: 3px">期望输出 stdout</div>
                    <n-input v-model:value="tc.output" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" placeholder="程序应输出的内容（为空表示期望无输出）" style="font-family: Consolas, monospace" />
                  </div>
                </div>
              </div>
              <div><n-button size="small" @click="addTestCase(q)">+ 添加测试用例</n-button></div>
            </div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">初始代码模板</label>
            <div class="ctl"><CodeEditor v-model="q.starter_code" placeholder="可选，学生答题框中的占位提示代码" height="200px" /></div>
          </div>
          <div class="form-row" style="align-items: flex-start">
            <label style="padding-top: 6px">参考答案 / 评分要点</label>
            <div class="ctl"><n-input v-model:value="q.reference" type="textarea" :autosize="{ minRows: 4, maxRows: 10 }" placeholder="仅供参考，自动判分使用测试用例" /></div>
          </div>
        </template>
      </div>

      <div class="panel">
        <div class="row">
          <span>添加题目：</span>
          <n-button size="small" @click="addQ('single')">+ 单选题</n-button>
          <n-button size="small" @click="addQ('multiple')">+ 多选题</n-button>
          <n-button size="small" @click="addQ('judge')">+ 判断题</n-button>
          <n-button size="small" @click="addQ('blank')">+ 代码填空题</n-button>
          <n-button size="small" @click="addQ('program')">+ 程序题(Python)</n-button>
        </div>
        <div class="row" style="margin-top: 14px">
          <span class="muted">共 {{ form.questions.length }} 题，总分 {{ totalScore }} 分</span>
          <span style="flex: 1"></span>
          <n-button :disabled="saving" @click="emit('cancel')">返回列表</n-button>
          <n-button type="primary" :disabled="saving" :loading="saving" @click="savePaper">{{ saving ? '保存中…' : '保存试卷' }}</n-button>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, onMounted } from 'vue'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'
import RichEditor from './RichEditor.vue'
import CodeEditor from '../shared/CodeEditor.vue'

const props = defineProps<{ paperId?: string }>()
const emit = defineEmits<{ (e: 'saved', paper: any): void; (e: 'cancel'): void }>()
const fb = useFeedback()

const loading = ref(false)
const saving = ref(false)
const editError = ref('')
let keySeq = 0

const form = reactive<any>({ id: '', title: '', duration_min: 60, multiple_partial: false, questions: [] as any[] })

const typeOptions = [
  { label: '单选题', value: 'single' },
  { label: '多选题', value: 'multiple' },
  { label: '判断题', value: 'judge' },
  { label: '代码填空题', value: 'blank' },
  { label: '程序题(Python)', value: 'program' },
]

const scoringOptions = [
  { label: '正常判分', value: '' },
  { label: '全员给分', value: 'full_credit' },
  { label: '作废', value: 'void' },
]
const originalScoring = new Map<string, string>()
const totalScore = computed(() => {
  let s = 0
  for (const q of form.questions) if (q.scoring !== 'void') s += Number(q.score) || 0
  return Math.round(s * 100) / 100
})

function typeLabel(t: string) {
  const m: Record<string, string> = { single: '单选题', multiple: '多选题', judge: '判断题', blank: '代码填空题', program: '程序题' }
  return m[t] || t
}

function makeQuestion(type: string, id: string): any {
  const base: any = { _key: ++keySeq, id, type, scoring: '', stem: '', score: type === 'program' ? 20 : 2 }
  if (type === 'single' || type === 'multiple') {
    base.options = [
      { key: 'A', text: '' },
      { key: 'B', text: '' },
      { key: 'C', text: '' },
      { key: 'D', text: '' },
    ]
    base.answer = []
  } else if (type === 'judge') {
    base.answer = true
  } else if (type === 'blank') {
    base.code_template = ''
    base.blanks = [{ accept: [], ignore_case: false }]
    base.run_input = ''
    base.time_limit_ms = 2000
  } else if (type === 'program') {
    base.language = 'python'
    base.starter_code = ''
    base.test_cases = [{ input: '', output: '' }]
    base.time_limit_ms = 2000
    base.reference = ''
  }
  return base
}

function nextQid(): string {
  const used = new Set(form.questions.map((q: any) => (q.id || '').trim()))
  let n = form.questions.length + 1
  while (used.has('q' + n)) n++
  return 'q' + n
}

function addQ(type: string) {
  form.questions.push(makeQuestion(type, nextQid()))
}

async function removeQ(idx: number) {
  if (!(await fb.confirm('确定删除这道题吗？'))) return
  form.questions.splice(idx, 1)
}

function moveQ(idx: number, dir: number) {
  const j = idx + dir
  if (j < 0 || j >= form.questions.length) return
  const arr = form.questions
  const t = arr[idx]
  arr[idx] = arr[j]
  arr[j] = t
}

function changeQType(q: any, type: string) {
  q.type = type
  onTypeChange(q)
}

function onTypeChange(q: any) {
  const type = q.type
  if (type === 'single' || type === 'multiple') {
    if (!q.options || !q.options.length) q.options = [{ key: 'A', text: '' }, { key: 'B', text: '' }, { key: 'C', text: '' }, { key: 'D', text: '' }]
    if (!Array.isArray(q.answer)) q.answer = []
  } else if (type === 'judge') {
    if (typeof q.answer !== 'boolean') q.answer = true
  } else if (type === 'blank') {
    if (typeof q.code_template !== 'string') q.code_template = ''
    if (!q.blanks || !q.blanks.length) q.blanks = [{ accept: [], ignore_case: false }]
    if (!q.time_limit_ms) q.time_limit_ms = 2000
    if (typeof q.run_input !== 'string') q.run_input = ''
  } else if (type === 'program') {
    q.language = 'python'
    if (!q.time_limit_ms) q.time_limit_ms = 2000
    if (!Array.isArray(q.test_cases)) q.test_cases = [{ input: '', output: '' }]
  }
}

function addOption(q: any) {
  const keys = q.options.map((o: any) => o.key)
  let code = 65
  while (keys.includes(String.fromCharCode(code)) && code < 90) code++
  q.options.push({ key: String.fromCharCode(code), text: '' })
}

function removeOption(q: any, idx: number) {
  const removed = q.options[idx]
  q.options.splice(idx, 1)
  if (Array.isArray(q.answer)) q.answer = q.answer.filter((k: string) => k !== removed.key)
}

function changeOptionKey(q: any, idx: number, raw: string) {
  const old = q.options[idx].key
  const val = (raw || '').trim().toUpperCase()
  q.options[idx].key = val
  if (Array.isArray(q.answer)) q.answer = q.answer.map((k: string) => (k === old ? val : k))
}

function toggleMultiple(q: any, key: string, checked: boolean) {
  const arr: string[] = Array.isArray(q.answer) ? q.answer.slice() : []
  if (checked) {
    if (!arr.includes(key)) arr.push(key)
  } else {
    const i = arr.indexOf(key)
    if (i >= 0) arr.splice(i, 1)
  }
  arr.sort()
  q.answer = arr
}

function addBlank(q: any) {
  if (!Array.isArray(q.blanks)) q.blanks = []
  if (typeof q.code_template !== 'string') q.code_template = ''
  q.blanks.push({ accept: [], ignore_case: false })
  const n = q.blanks.length
  if (!new RegExp(`\\{\\{\\s*${n}\\s*\\}\\}`).test(q.code_template)) {
    const tpl: string = q.code_template
    q.code_template = (tpl ? (tpl.endsWith('\n') ? tpl : tpl + '\n') : '') + `{{${n}}}`
  }
}

function addTestCase(q: any) {
  if (!Array.isArray(q.test_cases)) q.test_cases = []
  q.test_cases.push({ input: '', output: '' })
}

function acceptText(b: any) {
  return (b.accept || []).join(' | ')
}

function onAcceptInput(b: any, v: string) {
  b.accept = (v || '').split(/[|｜]/).map((s) => s.trim()).filter((s) => s !== '')
}

async function load() {
  editError.value = ''
  if (!props.paperId) {
    Object.assign(form, { id: '', title: '', duration_min: 60, multiple_partial: false, questions: [] })
    return
  }
  loading.value = true
  try {
    const d = await adminApi<any>('GET', `/api/admin/papers/${encodeURIComponent(props.paperId)}`)
    form.id = d.id
    form.title = d.title
    form.duration_min = d.duration_min || 60
    form.multiple_partial = !!d.multiple_partial
    form.questions = (d.questions || []).map((q: any) => {
      const nq = makeQuestion(q.type, q.id)
      nq.stem = q.stem || ''
      nq.score = q.score
      nq.scoring = q.scoring || ''
      originalScoring.set(q.id, nq.scoring)
      if (q.type === 'single' || q.type === 'multiple') {
        nq.options = (q.options || []).map((o: any) => ({ key: o.key, text: o.text }))
        nq.answer = Array.isArray(q.answer) ? q.answer.slice() : []
      } else if (q.type === 'judge') {
        nq.answer = typeof q.answer === 'boolean' ? q.answer : true
      } else if (q.type === 'blank') {
        nq.code_template = q.code_template || ''
        nq.blanks = (q.blanks || []).map((b: any) => ({ accept: (b.accept || []).slice(), ignore_case: !!b.ignore_case, trim: b.trim }))
        nq.run_input = q.run_input || ''
        nq.time_limit_ms = q.time_limit_ms || 2000
      } else if (q.type === 'program') {
        nq.language = 'python'
        nq.starter_code = q.starter_code || ''
        nq.test_cases = Array.isArray(q.test_cases) && q.test_cases.length
          ? q.test_cases.map((tc: any) => ({ input: tc.input || '', output: tc.output || '' }))
          : [{ input: '', output: '' }]
        nq.time_limit_ms = q.time_limit_ms || 2000
        nq.reference = q.reference || ''
      }
      return nq
    })
  } catch (e: any) {
    editError.value = e.message || '加载试卷失败'
  } finally {
    loading.value = false
  }
}

async function savePaper() {
  if (saving.value) return
  editError.value = ''
  if (!form.title || !form.title.trim()) {
    editError.value = '请填写试卷标题'
    window.scrollTo(0, 0)
    return
  }
  if (!form.questions.length) {
    editError.value = '试卷至少需要 1 道题'
    window.scrollTo(0, 0)
    return
  }
  const questions = form.questions.map((q: any) => {
    const base: any = { id: (q.id || '').trim(), type: q.type, scoring: q.scoring || undefined, stem: q.stem || '', score: Number(q.score) || 0 }
    if (q.type === 'single' || q.type === 'multiple') {
      base.options = (q.options || []).map((o: any) => ({ key: (o.key || '').trim(), text: (o.text || '').trim() }))
      base.answer = Array.isArray(q.answer) ? q.answer.slice() : []
    } else if (q.type === 'judge') {
      base.answer = q.answer === false ? false : true
    } else if (q.type === 'blank') {
      base.code_template = q.code_template || ''
      base.blanks = (q.blanks || []).map((b: any) => ({ accept: b.accept || [], ignore_case: !!b.ignore_case, trim: b.trim }))
      base.run_input = q.run_input || ''
      base.time_limit_ms = Number(q.time_limit_ms) || 2000
    } else if (q.type === 'program') {
      base.language = 'python'
      base.starter_code = q.starter_code || ''
      base.test_cases = (q.test_cases || []).map((tc: any) => ({ input: tc.input || '', output: tc.output || '' }))
      base.time_limit_ms = Number(q.time_limit_ms) || 2000
      base.reference = q.reference || ''
    }
    return base
  })
  const payload = {
    id: form.id,
    title: form.title.trim(),
    duration_min: Number(form.duration_min) || 60,
    multiple_partial: !!form.multiple_partial,
    questions,
  }
  saving.value = true
  try {
    const changes: string[] = []
    questions.forEach((q: any, i: number) => {
      if ((originalScoring.get(q.id) || '') === (q.scoring || '')) return
      const label = scoringOptions.find(o => o.value === (q.scoring || ''))?.label
      changes.push(`第 ${i + 1} 题${label}`)
    })
    if (changes.length) {
      const msg = `${changes.join('、')}。保存后试卷满分为 ${totalScore.value} 分。调整只对新版生效。已安排的场次继续使用原卷和原计分规则。`
      if (!(await fb.confirm(msg, '确认保存新版计分规则？'))) return
    }
    const doc = await adminApi<any>('POST', '/api/admin/papers/save', payload)
    emit('saved', doc)
  } catch (e: any) {
    editError.value = e.message || '保存失败'
    window.scrollTo(0, 0)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.scoring-label { margin-left: 12px; color: var(--muted); }
.q-edit .ctl.row { flex-wrap: wrap; }
.tc-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
@media (max-width: 640px) {
  .tc-grid { grid-template-columns: 1fr; }
}
</style>
