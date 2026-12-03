// TAB_SPACE_WIDTH is the default tab space width.
export const TAB_SPACE_WIDTH = 2;

// DEFAULT_LIST_MEMOS_PAGE_SIZE is the default page size for list memos request.
export const DEFAULT_LIST_MEMOS_PAGE_SIZE = 16;

// LOADING_INDICATOR_DELAY_MS is how long a load must take before the loading spinner appears.
// Loads that finish faster than this never render the spinner, avoiding a flash on fast/self-hosted networks.
export const LOADING_INDICATOR_DELAY_MS = 250;

const GITHUB_REPOSITORY_URL = "https://github.com/amrelhusseiny/seshat";
const DOCS_ROOT_URL = `${GITHUB_REPOSITORY_URL}/blob/main/docs`;

// Help opens the fork's own guides in the repository, not the upstream Memos site.
export const DOCUMENTATION_URL = `${DOCS_ROOT_URL}/README.md`;
export const API_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/api.md`;
export const DEPLOY_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/deploy.md`;
export const ACCESS_TOKEN_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/api.md#personal-access-tokens`;
export const FILTER_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/usage/filter-expressions.md`;
export const WEBHOOK_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/integrations/webhooks.md`;
export const SSO_DOCUMENTATION_URL = `${DOCS_ROOT_URL}/integrations/sso.md`;
export const GITHUB_URL = GITHUB_REPOSITORY_URL;

// The guide explains the upstream companion extension and links to its stores.
export const WEB_CLIPPER_URL = `${DOCS_ROOT_URL}/integrations/web-clipper.md`;
