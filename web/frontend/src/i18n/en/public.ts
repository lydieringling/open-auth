export default {
  notFound: {
    title: 'Page not found',
    description: 'The page may have moved or the link may be incorrect.',
  },
  overview: {
    heading: 'Single sign-on',
    description: '{{brand}} manages sign-in, application access and organization permissions for internal systems.',
    openManual: 'Open user manual',
    capabilities: {
      singleSignOn: {
        title: 'Single sign-on',
        description: 'Use one account to access approved applications with a username or verified email.',
      },
      admission: {
        title: 'Application admission',
        description: 'Applications check account, organization and grants before starting a session.',
      },
      organizations: {
        title: 'Organization management',
        description: 'Employees submit requests. Administrators manage members, approvals and grants within their scope.',
      },
    },
  },
  manual: {
    search: 'Search manual',
    noMatch: 'No matches',
    previousMatch: 'Previous match',
    nextMatch: 'Next match',
    clearSearch: 'Clear search',
    contents: 'Contents',
    expand: 'Expand sections',
    collapse: 'Collapse sections',
    backToContents: 'Back to contents',
    introduction: 'Find help with accounts, organization management, personnel records and applications. Application maintainers can consult the guide and protocol below.',
    documents: {
      title: 'Integration documents',
      tableLabel: 'Document table',
      viewSource: 'View original',
      empty: 'This document is empty.',
    },
  },
} as const;
