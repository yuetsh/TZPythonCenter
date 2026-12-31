import { createRouter, createWebHistory } from 'vue-router'
import OverviewTab from './OverviewTab.vue'
import SubmissionsTab from './SubmissionsTab.vue'
import BatchesTab from './BatchesTab.vue'
import SchoolsTab from './SchoolsTab.vue'
import PapersTab from './PapersTab.vue'
import RosterTab from './RosterTab.vue'
import SettingsTab from './SettingsTab.vue'

export const adminTabs = [
  { key: 'overview', label: '概览', path: '/' },
  { key: 'submissions', label: '成绩查询', path: '/submissions' },
  { key: 'batches', label: '上报批次', path: '/batches' },
  { key: 'schools', label: '学校与机房', path: '/schools' },
  { key: 'papers', label: '试卷库', path: '/papers' },
  { key: 'rosters', label: '学生名单库', path: '/rosters' },
  { key: 'teacher-rosters', label: '教师名单库', path: '/teacher-rosters' },
  { key: 'settings', label: '系统设置', path: '/settings' },
]

export const router = createRouter({
  history: createWebHistory('/'),
  routes: [
    { path: '/', name: 'overview', component: OverviewTab, meta: { tab: 'overview' } },
    { path: '/submissions', name: 'submissions', component: SubmissionsTab, meta: { tab: 'submissions' } },
    { path: '/batches', name: 'batches', component: BatchesTab, meta: { tab: 'batches' } },
    { path: '/schools', name: 'schools', component: SchoolsTab, meta: { tab: 'schools' } },
    { path: '/papers', name: 'papers', component: PapersTab, meta: { tab: 'papers' } },
    { path: '/rosters', name: 'rosters', component: RosterTab, props: { kind: 'student' }, meta: { tab: 'rosters' } },
    { path: '/teacher-rosters', name: 'teacher-rosters', component: RosterTab, props: { kind: 'teacher' }, meta: { tab: 'teacher-rosters' } },
    { path: '/settings', name: 'settings', component: SettingsTab, meta: { tab: 'settings' } },
    { path: '/admin', redirect: '/' },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})
