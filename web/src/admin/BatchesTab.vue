<template>
  <div>
    <n-alert v-if="error" type="error" :bordered="false" style="margin-bottom: 14px">{{ error }}</n-alert>

    <div class="panel">
      <div class="panel-title-row">
        <h3>上报批次（最近 100 条）</h3>
        <n-button size="small" @click="load">刷新</n-button>
      </div>
      <div v-if="loading" class="empty">加载中…</div>
      <BatchesTable v-else :list="list" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { adminApi } from '../shared/api'
import BatchesTable from './BatchesTable.vue'

const list = ref<any[]>([])
const loading = ref(false)
const error = ref('')

async function load() {
  loading.value = true
  try {
    list.value = (await adminApi<any[]>('GET', '/api/admin/batches?limit=100')) || []
    error.value = ''
  } catch (e: any) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
