<template>
  <div class="a-app">
    <div v-if="!booted" class="a-center">加载中…</div>

    <!-- 登录 -->
    <div v-else-if="!me" class="a-login">
      <div class="a-login-card card">
        <div class="a-brand">
          <div class="a-logo">Py</div>
          <h1>台州市中职Python技能测试数据中心</h1>
          <p class="muted" style="margin: 0">汇总各机房上报的考试成绩，请使用管理员账号登录。</p>
        </div>
        <form @submit.prevent="doLogin">
          <label class="a-label">用户名</label>
          <n-input v-model:value="loginForm.username" autocomplete="username" placeholder="admin" />
          <label class="a-label">密码</label>
          <n-input v-model:value="loginForm.password" type="password" show-password-on="click" autocomplete="current-password" placeholder="请输入密码" />
          <n-alert v-if="loginError" type="error" :bordered="false" style="margin-top: 12px">{{ loginError }}</n-alert>
          <n-button type="primary" block attr-type="submit" style="margin-top: 16px" :disabled="busy" :loading="busy">
            {{ busy ? '登录中…' : '登录' }}
          </n-button>
        </form>
      </div>
    </div>

    <!-- 主界面 -->
    <template v-else>
      <aside class="a-side">
        <div class="a-side-brand">
          <div class="a-logo small">Py</div>
          <div>
            <div class="a-side-title">台州市中职Python</div>
            <div class="a-side-title">技能测试数据中心</div>
          </div>
        </div>
        <nav class="a-nav">
          <button v-for="t in tabs" :key="t.key" :class="{ active: tab === t.key }" @click="switchTab(t.key)">
            {{ t.label }}
          </button>
        </nav>
        <div class="a-side-foot">
          <span class="small-text muted">v{{ me.version || '0.2.1' }}</span>
          <n-button size="small" quaternary style="color: #cbd5e1" @click="doLogout">退出登录</n-button>
        </div>
      </aside>
      <div class="a-main">
        <header class="a-top">
          <h2>{{ currentTabLabel }}</h2>
          <div class="row" style="gap: 12px; align-items: center; flex-wrap: wrap">
            <span class="muted">{{ me.app_name || '台州市中职Python技能测试数据中心' }}</span>
            <span class="muted">管理员：{{ me.username }}</span>
          </div>
        </header>
        <div class="a-content">
          <router-view v-slot="{ Component }">
            <component :is="Component" :me="me" @password-changed="fetchMe" />
          </router-view>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { adminApi, setCsrfToken, setUnauthorizedHandler } from '../shared/api'
import { adminTabs } from './router'

const route = useRoute()
const router = useRouter()
const tabs = adminTabs

const booted = ref(false)
const me = ref<any>(null)
const busy = ref(false)
const loginError = ref('')
const loginForm = reactive({ username: 'admin', password: '' })

const tab = computed(() => (route.meta.tab as string) || 'overview')
const currentTabLabel = computed(() => tabs.find((t) => t.key === tab.value)?.label || '')

function switchTab(key: string) {
  if (tabs.some((x) => x.key === key)) router.push({ name: key })
}

async function fetchMe() {
  try {
    const data = await adminApi<any>('GET', '/api/admin/me')
    setCsrfToken(data.csrf_token || '')
    me.value = data
  } catch (e: any) {
    setCsrfToken('')
    me.value = null
  }
}

async function doLogin() {
  if (busy.value) return
  loginError.value = ''
  if (!loginForm.username || !loginForm.password) {
    loginError.value = '请输入用户名和密码'
    return
  }
  busy.value = true
  try {
    const data = await adminApi<any>('POST', '/api/admin/login', { username: loginForm.username.trim() || 'admin', password: loginForm.password })
    setCsrfToken(data.csrf_token || '')
    loginForm.password = ''
    await fetchMe()
  } catch (e: any) {
    loginError.value = e.message || '登录失败'
  } finally {
    busy.value = false
  }
}

async function doLogout() {
  try {
    await adminApi('POST', '/api/admin/logout')
  } catch (e) {
    /* ignore */
  }
  setCsrfToken('')
  me.value = null
  loginError.value = ''
  router.push({ name: 'overview' })
  booted.value = true
}

onMounted(async () => {
  setUnauthorizedHandler(() => {
    setCsrfToken('')
    me.value = null
  })
  await fetchMe()
  booted.value = true
})
</script>
