import {
  IconAdjustmentsHorizontal,
  IconBulb,
  IconChartBar,
  IconCopy,
  IconEye,
  IconPlayerPause,
  IconDownload,
  IconRefresh,
  IconSpeakerphone,
  IconThumbDown,
  IconThumbUp,
  IconAlertCircle,
  IconAlertTriangle,
  IconArrowRight,
  IconBell,
  IconBold,
  IconBox,
  IconBrandGithub,
  IconBrightness,
  IconCalendar,
  IconCheck,
  IconChevronDown,
  IconChevronLeft,
  IconChevronRight,
  IconChevronUp,
  IconChevronsDown,
  IconChevronsLeft,
  IconChevronsRight,
  IconCircleCheck,
  IconCirclePlus,
  IconCircleX,
  IconClock,
  IconCode,
  IconCommand,
  IconCreditCard,
  IconDots,
  IconDotsVertical,
  IconEdit,
  IconExternalLink,
  IconEyeOff,
  IconFile,
  IconFileText,
  IconFileTypePdf,
  IconFileTypeDoc,
  IconFileTypeXls,
  IconFileZip,
  IconFolder,
  IconInfoCircle,
  IconItalic,
  IconLayoutDashboard,
  IconLoader2,
  IconLogout,
  IconMusic,
  IconPalette,
  IconPhoto,
  IconPlus,
  IconProps,
  IconSearch,
  IconSelector,
  IconShare,
  IconSlash,
  IconSparkles,
  IconStar,
  IconTrash,
  IconTrendingUp,
  IconTypography,
  IconUnderline,
  IconUpload,
  IconUser,
  IconUserCircle,
  IconUsers,
  IconVideo,
  IconX
} from '@tabler/icons-react';

export type Icon = React.ComponentType<IconProps>;

export const Icons = {
  ecomMegaphone: IconSpeakerphone,
  ecomTrendingUp: IconTrendingUp,
  ecomPause: IconPlayerPause,
  ecomEye: IconEye,
  ecomPlus: IconPlus,
  ecomTrash2: IconTrash,
  ecomRefreshCw: IconRefresh,
  refresh: IconRefresh,
  download: IconDownload,
  ecomSearch: IconSearch,
  ecomFileText: IconFileText,
  ecomStar: IconStar,
  ecomArrowRight: IconArrowRight,
  ecomCopy: IconCopy,
  ecomBarChart3: IconChartBar,
  ecomThumbsUp: IconThumbUp,
  ecomThumbsDown: IconThumbDown,
  ecomLightbulb: IconBulb,
  // General
  alertCircle: IconAlertCircle,
  warning: IconAlertTriangle,
  check: IconCheck,
  circleCheck: IconCircleCheck,
  close: IconX,
  clock: IconClock,
  code: IconCode,
  dots: IconDots,
  ellipsis: IconDotsVertical,
  externalLink: IconExternalLink,
  info: IconInfoCircle,
  spinner: IconLoader2,
  search: IconSearch,
  trash: IconTrash,

  // Navigation / Chevrons
  chevronDown: IconChevronDown,
  chevronLeft: IconChevronLeft,
  chevronRight: IconChevronRight,
  chevronUp: IconChevronUp,
  chevronsDown: IconChevronsDown,
  chevronsLeft: IconChevronsLeft,
  chevronsRight: IconChevronsRight,
  chevronsUpDown: IconSelector,

  // Layout
  dashboard: IconLayoutDashboard,

  // User
  account: IconUserCircle,
  profile: IconUser,
  teams: IconUsers,

  // Brand
  github: IconBrandGithub,
  logo: IconCommand,

  // Communication
  notification: IconBell,
  video: IconVideo,

  // Files
  page: IconFile,
  post: IconFileText,
  fileTypePdf: IconFileTypePdf,
  fileTypeDoc: IconFileTypeDoc,
  fileTypeXls: IconFileTypeXls,
  fileZip: IconFileZip,
  media: IconPhoto,
  music: IconMusic,

  // Actions
  add: IconPlus,
  edit: IconEdit,
  upload: IconUpload,
  share: IconShare,
  logout: IconLogout,

  // Shapes / Indicators
  plusCircle: IconCirclePlus,
  xCircle: IconCircleX,

  // Theme
  brightness: IconBrightness,
  palette: IconPalette,

  // Commerce / Plans
  creditCard: IconCreditCard,
  product: IconBox,
  sparkles: IconSparkles,

  // Data / Charts
  eyeOff: IconEyeOff,
  adjustments: IconAdjustmentsHorizontal,

  // Text formatting
  bold: IconBold,
  italic: IconItalic,
  underline: IconUnderline,
  text: IconTypography,

  // Misc
  workspace: IconFolder,
  slash: IconSlash,
  calendar: IconCalendar
};
