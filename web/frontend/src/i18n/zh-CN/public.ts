export default {
  notFound: {
    title: '未找到页面',
    description: '你访问的页面可能已移动，或链接地址有误。',
  },
  overview: {
    heading: '统一认证接入平台',
    description: '{{brand}} 为内部业务应用提供统一登录、应用准入和组织权限管理。',
    openManual: '打开系统手册',
    capabilities: {
      singleSignOn: {
        title: '统一登录',
        description: '员工可用同一账号登录已获准的内部应用，支持登录名和已验证邮箱。',
      },
      admission: {
        title: '应用准入',
        description: '应用在建立业务会话前检查账号、组织与授权来源。',
      },
      organizations: {
        title: '组织管理',
        description: '员工发起组织申请，管理员按履职范围管理成员、审批和应用授权。',
      },
    },
  },
  manual: {
    search: '搜索手册',
    noMatch: '无结果',
    previousMatch: '上一个匹配',
    nextMatch: '下一个匹配',
    clearSearch: '清空搜索',
    contents: '本页目录',
    expand: '展开小节',
    collapse: '收起小节',
    backToContents: '返回目录',
    introduction: '按当前任务查阅账号与资料、组织管理、成员档案和应用使用。应用维护人员可继续查看接入指南与协议。',
    documents: {
      title: '接入文档',
      tableLabel: '文档表格',
      viewSource: '查看原文',
      empty: '文档暂时没有正文。',
    },
  },
} as const;
