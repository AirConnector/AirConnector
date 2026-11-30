export interface CommandParameter {
  name: string
  defaultValue?: string
  required: boolean
}

export interface ParsedCommandTemplate {
  parameters: CommandParameter[]
  render: (values: Record<string, string>) => string
}

const placeholderPattern = /\{\{([A-Za-z0-9_]+)(?::([^}\r\n]*))?\}\}/g

export function parseCommandTemplate(content: string): ParsedCommandTemplate {
  const ordered: CommandParameter[] = []
  const seen = new Map<string, CommandParameter>()
  for (const match of content.matchAll(placeholderPattern)) {
    const name = match[1]
    if (seen.has(name)) continue
    const parameter: CommandParameter = {
      name,
      defaultValue: match[2],
      required: match[2] === undefined,
    }
    seen.set(name, parameter)
    ordered.push(parameter)
  }

  return {
    parameters: ordered,
    render(values: Record<string, string>) {
      return content.replace(placeholderPattern, (_full, name: string, fallback?: string) => {
        const value = values[name]
        if (value !== undefined && value !== '') return value
        return fallback ?? ''
      })
    },
  }
}
