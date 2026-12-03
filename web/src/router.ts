import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/Login.vue'),
      meta: { public: true, title: '登录' },
    },
    {
      path: '/',
      component: () => import('@/components/AppLayout.vue'),
      children: [
        { path: '', redirect: '/hosts' },
        {
          path: 'hosts',
          name: 'hosts',
          component: () => import('@/views/Hosts.vue'),
          meta: { title: '主机资产', subtitle: '管理你的私有 Linux 主机与连接凭据' },
        },
        {
          path: 'workspace',
          name: 'workspace',
          component: () => import('@/views/Workspace.vue'),
          meta: { title: '终端工作区', subtitle: 'SSH 会话、快捷指令与 SFTP 文件管理', workspace: true },
        },
        {
          path: 'commands',
          name: 'commands',
          component: () => import('@/views/Commands.vue'),
          meta: { title: '常用指令库', subtitle: '为不同操作系统沉淀可复用的 Shell 指令' },
        },
        {
          path: 'credentials',
          name: 'credentials',
          component: () => import('@/views/Credentials.vue'),
          meta: { title: '凭据库', subtitle: '集中管理可复用的加密密码与 SSH 密钥' },
        },
        {
          path: 'users',
          name: 'users',
          component: () => import('@/views/Users.vue'),
          meta: { title: '用户管理', subtitle: '管理平台账号、角色与访问状态', admin: true },
        },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/hosts' },
  ],
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()

  if (to.meta.public) {
    if (auth.isAuthenticated && to.name === 'login') return '/hosts'
    return true
  }

  if (!auth.isAuthenticated) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  if (!auth.user) {
    try {
      await auth.fetchMe()
    } catch {
      auth.logout()
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }

  // Single-user deployments expose no user management surface at all.
  if (to.meta.admin && auth.isSingleUser) return '/hosts'

  // Roles are revalidated server-side on every /users API call; refresh the
  // cached role on admin route entry so demoted or disabled admins lose the
  // UI entry point even before their token expires.
  if (to.meta.admin) {
    try {
      await auth.fetchMe()
    } catch {
      auth.logout()
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }
  if (to.meta.admin && !auth.isAdmin) return '/hosts'
  return true
})

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = title ? `${title} · AirConnector` : 'AirConnector · WebSSH & SFTP'
})

export default router
