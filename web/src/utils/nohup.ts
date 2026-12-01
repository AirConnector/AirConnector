function shellQuote(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function timestamp(): string {
  const now = new Date()
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
}

export function wrapNohupCommand(command: string): string {
  const logPath = `/tmp/ac_task_${timestamp()}.log`
  const safeCommand = shellQuote(command.trimEnd())
  return `nohup sh -c ${safeCommand} > ${logPath} 2>&1 & _pid=$!; echo "[AirConnector] PID=$_pid LOG=${logPath}"; tail -f ${logPath}`
}
