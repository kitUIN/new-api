import assert from 'node:assert/strict'
import { test } from 'node:test'
import { userSchema } from '../types'
import {
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformUserToFormDefaults,
  userFormSchema,
} from './user-form'

test('user concurrency distinguishes blank, zero and a positive override', () => {
  const defaults = { ...USER_FORM_DEFAULT_VALUES, username: 'test' }
  for (const limit of [null, 0, 6]) {
    const form = userFormSchema.parse({ ...defaults, concurrency_limit: limit })
    const payload = transformFormDataToPayload(form)
    assert.equal(payload.concurrency_limit, limit ?? -1)
    const user = userSchema.parse({
      ...payload,
      id: 1,
      quota: 0,
      used_quota: 0,
      request_count: 0,
      group: 'default',
      status: 1,
    })
    const edit = transformUserToFormDefaults(user)
    assert.equal(edit.concurrency_limit, limit)
    assert.equal(
      transformFormDataToPayload(edit, user.id).concurrency_limit,
      limit ?? -1
    )
  }
  for (const limit of [-1, 2.5, 100000001]) {
    assert.equal(
      userFormSchema.safeParse({ ...defaults, concurrency_limit: limit })
        .success,
      false
    )
  }
})
