import type { App } from 'vue'
import type { GlobalThemeOverrides } from 'naive-ui'
import {
  NAlert,
  NButton,
  NCheckbox,
  NInput,
  NInputNumber,
  NModal,
  NRadio,
  NRadioGroup,
  NSelect,
  NSpin,
  NTag,
} from 'naive-ui'

const components = {
  NAlert,
  NButton,
  NCheckbox,
  NInput,
  NInputNumber,
  NModal,
  NRadio,
  NRadioGroup,
  NSelect,
  NSpin,
  NTag,
}

export function installNaive(app: App) {
  for (const [name, comp] of Object.entries(components)) {
    app.component(name, comp)
  }
}

export const themeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#7c3aed',
    primaryColorHover: '#6d28d9',
    primaryColorPressed: '#5b21b6',
    primaryColorSuppl: '#7c3aed',
    borderRadius: '8px',
    fontFamily: '"Microsoft YaHei", "PingFang SC", system-ui, -apple-system, "Segoe UI", sans-serif',
    fontSize: '14px',
  },
  Button: {
    borderRadiusSmall: '8px',
    borderRadiusMedium: '8px',
  },
  Input: {
    borderRadius: '8px',
  },
  Select: {
    peers: {
      InternalSelection: {
        borderRadius: '8px',
      },
    },
  },
  Card: {
    borderRadius: '12px',
  },
  Modal: {
    borderRadius: '12px',
  },
  Dialog: {
    borderRadius: '12px',
  },
}
