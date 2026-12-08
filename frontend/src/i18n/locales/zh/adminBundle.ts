import adminAccessKeys from './adminAccessKeys'
import channels from './admin/channels'
import accounts from './admin/accounts'
import ops from './admin/ops'
import settings from './admin/settings'
import audit from './admin/audit'
import promptAudit from './admin/promptAudit'
import plugins from './admin/plugins'

export default {
  adminAccessKeys,
  admin: {
    ...channels,
    ...accounts,
    ...ops,
    ...settings,
    ...audit,
    ...promptAudit,
    ...plugins,
  },
}
