import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';

export function formatJavaCheckMessage(jc: model.JavaCheckResult): string {
  if (!jc.selectedPath && (!jc.selectedMajor || jc.selectedMajor <= 0)) {
    return t('progress.javaMissing', { mc: jc.mcVersion, min: jc.minJava });
  }
  if (jc.compatible) {
    const vendor =
      jc.installations?.find((i) => i.path === jc.selectedPath)?.vendor ||
      jc.installations?.find((i) => i.majorVersion === jc.selectedMajor)?.vendor ||
      'Java';
    return t('progress.javaReady', { major: jc.selectedMajor, vendor, mc: jc.mcVersion });
  }
  return t('progress.javaOutdated', { major: jc.selectedMajor, mc: jc.mcVersion, min: jc.minJava });
}

export function localizeProgressMessage(raw: string | undefined): string {
  const s = (raw || '').trim();
  if (!s) return t('wizard.working');

  let m: RegExpMatchArray | null;

  if ((m = s.match(/^Preparando instalación de (.+?) (.+?)\.\.\.$/))) {
    return t('progress.preparingInstall', { type: m[1], version: m[2] });
  }
  if ((m = s.match(/^Descargando Java (\d+) \(Eclipse Temurin\)\.\.\.$/))) {
    return t('progress.downloadingJava', { major: m[1] });
  }
  if ((m = s.match(/^Consultando Adoptium Temurin JRE (\d+)\.\.\.$/))) {
    return t('progress.fetchingJava', { major: m[1] });
  }
  if ((m = s.match(/^Extrayendo Java (\d+) portable\.\.\.$/))) {
    return t('progress.extractingJava', { major: m[1] });
  }
  if ((m = s.match(/^Java (\d+) portable instalado correctamente\.$/))) {
    return t('progress.javaInstalled', { major: m[1] });
  }
  if ((m = s.match(/^Descargando mods del Modpack \((\d+)\/(\d+)\)\.\.\.$/))) {
    return t('progress.downloadingModpackMods', { current: m[1], total: m[2] });
  }
  if ((m = s.match(/^Procesando mods de CurseForge \((\d+)\/(\d+)\)\.\.\.$/))) {
    return t('progress.processingCfMods', { current: m[1], total: m[2] });
  }
  if ((m = s.match(/^Descargando Server Pack oficial \((.+?)\)\.\.\.$/))) {
    return t('progress.downloadingServerPack', { name: m[1] });
  }
  if ((m = s.match(/^Descargando manifest del Modpack \((.+?)\)\.\.\.$/))) {
    return t('progress.downloadingManifest', { name: m[1] });
  }
  if (s === 'Descargando e inspeccionando Modpack...') {
    return t('progress.inspectingModpack');
  }
  if (s === 'Preparando Modpack...') {
    return t('progress.preparingModpack');
  }
  if (s === 'Creando backup preventivo del mundo...') {
    return t('progress.preventiveBackup');
  }
  if (s === 'Extrayendo archivos del Server Pack...') {
    return t('progress.extractingServerPack');
  }
  if ((m = s.match(/^Reintentando descarga de (.+?) \((\d+)\/(\d+)\)\.\.\.$/))) {
    return t('progress.retryingDownload', { item: m[1], attempt: m[2], max: m[3] });
  }
  if ((m = s.match(/^Descargando (.+?)\.\.\.$/))) {
    return t('progress.downloadingItem', { item: m[1] });
  }
  if ((m = s.match(/^Verificando integridad \((.+?)\)\.\.\.$/))) {
    return t('progress.verifyingIntegrity', { algo: m[1] });
  }
  if (s === 'Verificando integridad SHA-256...') {
    return t('progress.verifyingIntegrity', { algo: 'SHA-256' });
  }
  if (s === 'Generando eula.txt y configuración inicial...') {
    return t('progress.generatingConfig');
  }
  if ((m = s.match(/^Ejecutando instalador oficial de (.+?) \(--installServer\)\.\.\.$/))) {
    return t('progress.runningOfficialInstaller', { loader: m[1] });
  }
  if ((m = s.match(/^Instalando ([^:]+): (.+)$/))) {
    return t('progress.installingLoaderStep', { loader: m[1].trim(), step: m[2].trim() });
  }
  if ((m = s.match(/^Extrayendo paquete (.+?)\.\.\.$/))) {
    return t('progress.extractingPackage', { pkg: m[1] });
  }
  if ((m = s.match(/^Servidor "(.+?)" instalado correctamente\.$/))) {
    return t('progress.serverInstalled', { name: m[1] });
  }
  if ((m = s.match(/^Modpack instalado en "(.+?)" \((\d+) archivos\)\.$/))) {
    return t('progress.modpackInstalled', { name: m[1], count: m[2] });
  }
  if ((m = s.match(/^Modpack aplicado \((\d+) archivos instalados\)\.$/))) {
    return t('progress.modpackApplied', { count: m[1] });
  }
  if (s === 'Instalación cancelada por el usuario.') {
    return t('progress.installCanceled');
  }

  return s;
}
