import request from './request';

export function getBackupConfig() {
  return request({
    url: '/v1/backup/config',
    method: 'get'
  });
}

export function saveBackupConfig(data) {
  return request({
    url: '/v1/backup/config',
    method: 'post',
    data
  });
}

export function listBackups() {
  return request({
    url: '/v1/backup/list',
    method: 'get'
  });
}

export function createBackup(keep) {
  return request({
    url: '/v1/backup/create',
    method: 'post',
    params: keep ? { keep } : undefined
  });
}

export function deleteBackup(filename) {
  return request({
    url: `/v1/backup/${encodeURIComponent(filename)}`,
    method: 'delete'
  });
}

export function downloadBackupFile(filename) {
  return request({
    url: `/v1/backup/download/${encodeURIComponent(filename)}`,
    method: 'get',
    responseType: 'blob'
  });
}

export function downloadInstantBackup() {
  return request({
    url: '/v1/backup/download',
    method: 'get',
    responseType: 'blob'
  });
}
