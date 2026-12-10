import 'jest';
import { describe, expect, test } from '@jest/globals';
import { default as automation_data1 } from '../../../../backend/testing/hubharness/testdata/automations/0x000000000000000d.json';
import { default as automation_data2 } from '../../../../backend/testing/hubharness/testdata/automations/0x0000000000000013.json';

import { Automation } from '../../types/automation.type';

test('roundtrip serializing automation data', () => {
  automationData1IsEqualToDeserializedObject();
  automationData2IsEqualToDeserializedObject();
});

function automationData1IsEqualToDeserializedObject() {
  const json = JSON.stringify(automation_data1);

  const newAutomaton: Automation = JSON.parse(json);
  isEqualToValueAndNotNull(
    automation_data1,
    'id',
    newAutomaton.id
  );
  isEqualToValueAndNotNull(
    automation_data1,
    'friendlyname',
    newAutomaton.friendlyname
  );
  isEqualToValueAndNotNull(
    automation_data1,
    'description',
    newAutomaton.description
  );
  isEqualToValueAndNotNull(
    automation_data1,
    'enabled',
    newAutomaton.enabled
  );

  automation_data1.triggers.forEach((trigger, index) => {
    const newTrigger = newAutomaton.triggers[index];
    isEqualToValueAndNotNull(
      trigger,
      'name',
      newTrigger.name
    );

    trigger.conditions.forEach((condition, contIdx) => {
      const newCondition = newTrigger.conditions[contIdx];
      isEqualToValueAndNotNull(
        condition,
        'name',
        (newCondition as any).name
      );
      isEqualToValueAndNotNull(
        condition,
        'value',
        (newCondition as any).value
      );
      isEqualToValueAndNotNull(
        condition,
        'equality',
        (newCondition as any).equality
      );
    });

    const action = trigger.actions[0];
    const newAction = newTrigger.actions[0];

    isEqualToValueAndNotNull(action, 'id', newAction.id);
    isEqualToValueOrNull(
      action,
      'friendlyname',
      (newAction as any).friendlyname
    );
    isEqualToValueOrNull(
      action,
      'property',
      (newAction as any).property
    );

    isEqualToValueOrNull(action, 'data', (newAction as any).data);
  });
}

function automationData2IsEqualToDeserializedObject() {
  const json = JSON.stringify(automation_data2);

  const newAutomaton: Automation = JSON.parse(json);
  isEqualToValueAndNotNull(
    automation_data2,
    'id',
    newAutomaton.id
  );
  isEqualToValueAndNotNull(
    automation_data2,
    'friendlyname',
    newAutomaton.friendlyname
  );
  isEqualToValueAndNotNull(
    automation_data2,
    'description',
    newAutomaton.description
  );
  isEqualToValueAndNotNull(
    automation_data2,
    'enabled',
    newAutomaton.enabled
  );

  automation_data2.triggers.forEach((trigger, index) => {
    const newTrigger = newAutomaton.triggers[index];
    isEqualToValueAndNotNull(
      trigger,
      'name',
      newTrigger.name
    );

    trigger.conditions.forEach((condition, contIdx) => {
      const newCondition = newTrigger.conditions[contIdx];
      isEqualToValueAndNotNull(
        condition,
        'name',
        (newCondition as any).name
      );
      isEqualToValueAndNotNull(
        condition,
        'value',
        (newCondition as any).value
      );
      isEqualToValueAndNotNull(
        condition,
        'equality',
        (newCondition as any).equality
      );
    });

    const action = trigger.actions[0];
    const newAction = newTrigger.actions[0];

    isEqualToValueAndNotNull(action, 'id', newAction.id);
    isEqualToValueOrNull(
      action,
      'friendlyname',
      (newAction as any).friendlyname
    );
    isEqualToValueOrNull(
      action,
      'property',
      (newAction as any).property
    );

    isEqualToValueOrNull(action, 'data', (newAction as any).data);
  });
}
function isEqualToValueAndNotNull(
  obj: any,
  propName: string,
  value: any
) {
  expect(obj.hasOwnProperty(propName)).toBe(true);
  const srcValue = obj[propName];
  expect(value).not.toBeUndefined();
  expect(value).not.toBeNull();
  expect(value).not.toBe(null);
  expect(srcValue).toBe(value);
}

function isEqualToValueOrNull(
  obj: any,
  propName: string,
  value: any
) {
  const srcValue = obj[propName];
  expect(srcValue).toBe(value);
}
