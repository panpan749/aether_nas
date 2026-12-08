import { useState, type FormEvent } from 'react'
import { LockKeyhole } from 'lucide-react'
import { api, errText } from '../lib/api'
import { useSpace } from '../lib/context'
import { Button } from './ui/button'
import { Modal } from './ui/dialog'

export default function PasswordForm() {
  const { notify } = useSpace()
  const [open, setOpen] = useState(false)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  function close() {
    setOpen(false)
    setCurrent('')
    setNext('')
    setConfirmation('')
    setError('')
  }
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (next !== confirmation) {
      setError('两次输入的新密码不一致')
      return
    }
    setBusy(true)
    setError('')
    try {
      await api('account/password', 'PUT', {
        currentPassword: current,
        newPassword: next,
      })
      close()
      notify('密码已更新，其他设备需重新登录')
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="panel config">
      <div className="between">
        <div className="form-title">
          <LockKeyhole size={19} />
          <h2>账号安全</h2>
        </div>
        <Button variant="secondary" size="small" onClick={() => setOpen(true)}>
          修改密码
        </Button>
      </div>
      {open && (
        <Modal
          title="修改密码"
          description="保存后，此设备保持登录，其他设备需使用新密码登录。"
          onClose={() => {
            if (!busy) close()
          }}
        >
          <form className="form" onSubmit={submit}>
            <label>
              当前密码
              <input
                required
                type="password"
                autoComplete="current-password"
                value={current}
                onChange={(e) => setCurrent(e.target.value)}
              />
            </label>
            <label>
              新密码
              <input
                required
                type="password"
                autoComplete="new-password"
                value={next}
                onChange={(e) => setNext(e.target.value)}
              />
            </label>
            <label>
              确认新密码
              <input
                required
                type="password"
                autoComplete="new-password"
                value={confirmation}
                onChange={(e) => setConfirmation(e.target.value)}
              />
            </label>
            {error && (
              <p className="error" role="alert">
                {error}
              </p>
            )}
            <Button disabled={busy}>{busy ? '正在保存…' : '保存新密码'}</Button>
          </form>
        </Modal>
      )}
    </section>
  )
}
