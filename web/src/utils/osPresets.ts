export interface OSPreset {
  name: string
  label: string
  versions: string[]
}

export const osPresets: OSPreset[] = [
  { name: 'ubuntu', label: 'Ubuntu', versions: ['20.04', '22.04', '24.04', '*'] },
  { name: 'debian', label: 'Debian', versions: ['10', '11', '12', '13', '*'] },
  { name: 'centos', label: 'CentOS', versions: ['7', '8', '9', '*'] },
  { name: 'rocky', label: 'Rocky Linux', versions: ['8', '9', '10', '*'] },
  { name: 'almalinux', label: 'AlmaLinux', versions: ['8', '9', '10', '*'] },
  { name: 'alpine', label: 'Alpine', versions: ['3.19', '3.20', '3.21', '*'] },
  { name: 'rhel', label: 'RHEL', versions: ['7', '8', '9', '10', '*'] },
  { name: 'fedora', label: 'Fedora', versions: ['39', '40', '41', '*'] },
  { name: 'opensuse-leap', label: 'openSUSE Leap', versions: ['15.5', '15.6', '*'] },
  { name: '*', label: '全部系统', versions: ['*'] },
]

export function osLabel(name: string): string {
  if (name === '*') return '全部系统'
  return osPresets.find((item) => item.name === name)?.label || name
}

export function versionsFor(name: string): string[] {
  return osPresets.find((item) => item.name === name)?.versions || ['*']
}

export function targetLabel(name: string, version: string): string {
  if (name === '*' && version === '*') return '全部系统'
  if (name === '*') return `全部系统 · ${version}`
  return `${osLabel(name)} ${version === '*' ? '全部版本' : version}`
}
