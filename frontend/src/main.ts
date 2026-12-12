import { createApp } from 'vue'
import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import './styles/tokens.css'
import './styles/base.css'
import App from './App.vue'
import { tooltip } from './tooltip'

createApp(App).directive('tooltip', tooltip).mount('#app')
