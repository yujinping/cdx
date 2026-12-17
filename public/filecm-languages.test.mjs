import test from 'node:test';
import assert from 'node:assert/strict';

import { codeSpecFor } from './filecm.js';

const spec = (mode, mime) => ({ mode, mime });

test('Android XML、源码和配置文件沿用已有高亮模式', () => {
  assert.deepEqual(codeSpecFor('app/src/main/AndroidManifest.xml'), spec('xml', 'text/xml'));
  assert.deepEqual(codeSpecFor('app/src/main/res/layout/activity_main.xml'), spec('xml', 'text/xml'));
  assert.deepEqual(codeSpecFor('app/src/main/res/values/strings.xml'), spec('xml', 'text/xml'));
  assert.deepEqual(codeSpecFor('app/src/main/java/MainActivity.java'), spec('clike', 'text/x-java'));
  assert.deepEqual(codeSpecFor('app/src/main/java/MainActivity.kt'), spec('clike', 'text/x-kotlin'));
  assert.deepEqual(codeSpecFor('gradle.properties'), spec('properties', 'text/x-properties'));
  assert.deepEqual(codeSpecFor('gradle/libs.versions.toml'), spec('toml', 'text/x-toml'));
  assert.deepEqual(codeSpecFor('app/google-services.json'), spec('javascript', 'application/json'));
  assert.deepEqual(codeSpecFor('app/src/main/proto/model.proto'), spec('protobuf', 'text/x-protobuf'));
  assert.deepEqual(codeSpecFor('app/src/main/cpp/CMakeLists.txt'), spec('cmake', 'text/x-cmake'));
  assert.deepEqual(codeSpecFor('README.md'), spec('markdown', 'text/x-markdown'));
});

test('Gradle Groovy 与 Kotlin DSL 按各自语言高亮', () => {
  assert.deepEqual(codeSpecFor('build.gradle'), spec('groovy', 'text/x-groovy'));
  assert.deepEqual(codeSpecFor('app/SETTINGS.GRADLE'), spec('groovy', 'text/x-groovy'));
  assert.deepEqual(codeSpecFor('build.gradle.kts'), spec('clike', 'text/x-kotlin'));
  assert.deepEqual(codeSpecFor('settings.gradle.kts'), spec('clike', 'text/x-kotlin'));
});

test('AIDL、ProGuard 规则和 Gradle wrapper 使用对应模式', () => {
  assert.deepEqual(codeSpecFor('app/src/main/aidl/ILocalService.aidl'), spec('clike', 'text/x-java'));
  assert.deepEqual(codeSpecFor('proguard-rules.pro'), spec('proguard', 'text/x-proguard'));
  assert.deepEqual(codeSpecFor('app/CONSUMER-RULES.PRO'), spec('proguard', 'text/x-proguard'));
  assert.deepEqual(codeSpecFor('gradlew'), spec('shell', 'text/x-sh'));
});
