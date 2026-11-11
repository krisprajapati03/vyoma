import { createRouter, createWebHistory } from 'vue-router'

export default createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/t/:token', component: () => import('@/views/TableView.vue') },
    { path: '/:pathMatch(.*)*', component: () => import('@/views/HomeView.vue') },
  ],
})
