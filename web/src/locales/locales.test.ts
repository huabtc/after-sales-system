import { expect, test } from 'vitest'
import en from './en.json'
import zh from './zh.json'

const keys = (o: object, p = ''): string[] => Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' ? keys(v, p + k + '.') : [p + k]))

test('both languages have the same texts', () => {
  expect(keys(en).sort()).toEqual(keys(zh).sort())
})
