<template>
  <div class="table-wrap">
    <table>
      <thead>
        <tr>
          <th style="width: 56px">序号</th>
          <th class="nowrap">时间</th>
          <th>状态</th>
          <th>学校</th>
          <th>机房</th>
          <th>教师</th>
          <th>考试 ID</th>
          <th>场次</th>
          <th>记录数</th>
          <th>新增</th>
          <th>更新</th>
          <th>忽略</th>
          <th>来源 IP</th>
          <th>批次 ID</th>
          <th>错误信息</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(b, idx) in list" :key="b.id">
          <td class="muted">{{ idx + 1 }}</td>
          <td class="nowrap">{{ fmtDateTime(b.created_at) }}</td>
          <td>
            <span class="badge" :class="b.status === 'ok' ? 'ok' : 'err'">{{ b.status === 'ok' ? '成功' : '拒绝' }}</span>
          </td>
          <td>{{ b.school || '—' }}</td>
          <td>{{ b.room_name || b.room_id || '—' }}</td>
          <td>{{ b.teacher_name || '—' }}</td>
          <td class="mono">{{ b.exam_id }}</td>
          <td>{{ b.session_name || b.session_id || '—' }}</td>
          <td>{{ b.count }}</td>
          <td>{{ b.inserted }}</td>
          <td>{{ b.updated }}</td>
          <td>{{ b.ignored }}</td>
          <td class="mono">{{ b.remote_ip }}</td>
          <td class="mono break">{{ b.batch_id }}</td>
          <td class="wrap-cell">{{ b.error }}</td>
        </tr>
        <tr v-if="!list || list.length === 0"><td colspan="15" class="empty">暂无上报批次</td></tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { fmtDateTime } from '../shared/api'

defineProps<{ list: any[] }>()
</script>

<style scoped>
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; }
</style>
