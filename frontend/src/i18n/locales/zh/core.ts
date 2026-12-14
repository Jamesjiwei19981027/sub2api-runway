import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import docs from './docs'
import misc from './misc'
import adminOverview from './admin/overview'
import adminResources from './admin/resources'

export default {
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  ...docs,
  ...misc,
  // Shared admin namespaces referenced by user views/components (AppHeader, GroupBadge, UsageView, charts).
  admin: {
    ...adminOverview,
    ...adminResources,
  },
}
