import '@testing-library/jest-dom/vitest'
import { afterEach } from 'vitest'
import { cleanup } from '@testing-library/react'

afterEach(() => {
  cleanup()
  document.cookie = 'fitos_csrf=; Max-Age=0; path=/'
  document.cookie = '__Host-fitos_csrf=; Max-Age=0; path=/'
})
