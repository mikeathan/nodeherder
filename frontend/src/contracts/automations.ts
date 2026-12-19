import {
  Automation,
  AutomationTrigger,
  AutomationCondition,
  AutomationTriggerAction,
  AutomationTriggerConditions,
  IntegrationCondition,
  TimeSchedule,
  AutomationAction,
  AutomationStepAction,
  AutomationPresetCyclingAction,
  AutomationNotifyAction,
  SunEventType,
  AutomationActionTypes,
  ActionType,
  ConditionType,
  AutomationConditionTypes,
  TriggerType,
  TriggerTypes,
  PublishModes,
} from '@/types/automation.type';

export const EqualityOperators: string[] = ['=', '<=', '>=', '>', '<'];
export const NumericOperators: string[] = ['+', '-', '*'];

export const TimeScheduleTypes: string[] = ['enable', 'disable'];

export class DeviceAutomation implements Automation {
  id: string;
  type: string;
  friendlyname: string;
  description: string;
  enabled: boolean;
  triggers: Array<AutomationTrigger>;
  schedules: TimeSchedule[];

  constructor() {
    this.id = '';
    this.type = 'device';
    this.friendlyname = '';
    this.description = '';
    this.enabled = false;
    this.triggers = [];
    this.schedules = [];
  }
}

/** The editor represents no wait as zero; the hub expects the optional delay absent. */
export function automationPayload(automation: Automation): Automation {
  const recipe = { ...automation };
  // Inventory-only fields are not recipe data; never echo them to the hub/mock.
  delete recipe.status;
  delete recipe.issue;
  delete recipe.run;
  return {
    ...recipe,
    triggers: automation.triggers.map((trigger) => ({
      ...trigger,
      actions: trigger.actions.map((action) => {
        if (!isTriggerAction(action) || action.delay?.value !== 0) return action;
        const immediate = { ...action };
        delete immediate.delay;
        return immediate;
      }),
    })),
  };
}

export class EditableAutomationTrigger implements AutomationTrigger {
  name: string;
  type: TriggerType;
  conditions: AutomationTriggerConditions;
  actions: AutomationAction[];
  event?: SunEventType;
  offsetMinutes?: number;
  instanceId?: string;
  signal?: string;

  static create(): AutomationTrigger {
    const trigger = {} as EditableAutomationTrigger;
    trigger.name = '';
    trigger.type = TriggerTypes.DeviceTrigger;
    trigger.conditions = [];
    // trigger.action = new EditableActionTrigger(
    //   AutomationActionTypes.Trigger,
    // );

    trigger.actions = [];
    return new EditableAutomationTrigger(trigger);
  }

  static createFrom(trigger: AutomationTrigger): AutomationTrigger {
    return new EditableAutomationTrigger(trigger);
  }

  private constructor(trigger: AutomationTrigger) {
    this.name = trigger.name;
    this.conditions = trigger.conditions;
    this.actions = trigger.actions;
    this.type = trigger.type;
    this.event = trigger.event;
    this.offsetMinutes = trigger.offsetMinutes;
    this.instanceId = trigger.instanceId;
    this.signal = trigger.signal;
  }
}

export function isTriggerAction(action: AutomationAction | null): action is AutomationTriggerAction {
  return action?.type === AutomationActionTypes.Trigger;
}

export function isPresetCyclingAction(action: AutomationAction | null): action is AutomationPresetCyclingAction {
  return action?.type === AutomationActionTypes.PresetCycling;
}

export function isStepAction(action: AutomationAction | null): action is AutomationStepAction {
  return action?.type === AutomationActionTypes.Step;
}

/** Notify actions carry no target device (spec 105); id stays empty. */
export function isNotifyAction(action: AutomationAction | null): action is AutomationNotifyAction {
  return action?.type === AutomationActionTypes.Notify;
}

export function findActionExposes(action: AutomationAction): string[] {
  if (isStepAction(action)) {
    return action.steps.map((s) => {
      if (s.id == action.id) return s.property;
    }) as string[];
  }

  if (isTriggerAction(action)) {
    return action.exposes.map((expose) => expose.name);
  }
  if (isPresetCyclingAction(action)) {
    return [action.property];
  }

  return [];
}

export const getConditionTypes = (): ConditionType[] => {
  return Object.values(AutomationConditionTypes);
};

export const getActionTypes = (): ActionType[] => {
  return Object.values(AutomationActionTypes);
};

export const canTriggerManually = (trigger: AutomationTrigger): boolean => {
  return (
    trigger.conditions.length == 0 ||
    trigger.conditions.every((condition) => condition.type === AutomationConditionTypes.Time)
  );
};

export function createConditionFromType(type: ConditionType): AutomationCondition {
  switch (type) {
    case AutomationConditionTypes.Expose:
      return {
        type: type,
        name: '',
        value: null,
        equality: '=',
      } as AutomationCondition;

    case AutomationConditionTypes.Time:
      return {
        type: type,
        timeRange: {
          startAt: '',
          endAt: '',
        },
      } as AutomationCondition;

    case AutomationConditionTypes.Integration:
      return {
        type: type,
        instanceId: '',
        signal: '',
        equality: '=',
        value: null,
      } as IntegrationCondition;
  }
}

export function createActionFromType(type: ActionType): AutomationAction {
  switch (type) {
    case AutomationActionTypes.Trigger:
      return {
        id: '',
        type: type,
        exposes: [],
        publishMode: PublishModes.Batch,
        delay: { unit: 'seconds', value: 0 },
      } as AutomationTriggerAction;
    case AutomationActionTypes.Step:
      return { id: '', type: type, steps: [], property: '', data: null } as AutomationStepAction;

    case AutomationActionTypes.PresetCycling:
      return {
        id: '',
        type: type,
        property: '',
      } as AutomationPresetCyclingAction;
    case AutomationActionTypes.Notify:
      return {
        id: '',
        type: type,
        title: '',
        message: '',
        priority: 3,
      } as AutomationNotifyAction;
  }
}

export function isValid(trigger: AutomationTrigger): boolean {
  const r =
    trigger.name != '' &&
    trigger.actions.length > 0 &&
    trigger.actions.every((action) => action.id != '' || isNotifyAction(action));

  return r;
}
