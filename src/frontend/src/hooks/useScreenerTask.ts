import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api/client';
import type { TaskStatus } from '../types/screener';

interface UseScreenerTaskOptions {
  onCompleted?: (status: TaskStatus) => void;
  onError?: (message: string) => void;
}

export function useScreenerTask({ onCompleted, onError }: UseScreenerTaskOptions = {}) {
  const [activeTask, setActiveTask] = useState<TaskStatus | null>(null);
  const sseCleanupRef = useRef<(() => void) | null>(null);
  const onCompletedRef = useRef(onCompleted);
  onCompletedRef.current = onCompleted;
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;

  const attachTaskStream = useCallback((taskId: string) => {
    sseCleanupRef.current?.();
    sseCleanupRef.current = api.subscribeTaskEvents(taskId, (status) => {
      setActiveTask(status);
      if (status.status === 'completed') {
        onCompletedRef.current?.(status);
      }
    });
  }, []);

  useEffect(() => {
    api
      .getActiveTask()
      .then((task) => {
        if (task && task.status === 'running') {
          setActiveTask(task);
          attachTaskStream(task.task_id);
        }
      })
      .catch(() => {
        // ignore initial active-task check errors
      });

    return () => {
      sseCleanupRef.current?.();
    };
  }, [attachTaskStream]);

  const startTask = useCallback(
    (task: TaskStatus) => {
      setActiveTask(task);
      attachTaskStream(task.task_id);
    },
    [attachTaskStream],
  );

  const cancelTask = useCallback(async () => {
    if (!activeTask) return;
    try {
      const updated = await api.cancelTask(activeTask.task_id);
      setActiveTask(updated);
    } catch (err: unknown) {
      onErrorRef.current?.(err instanceof Error ? err.message : '取消任务失败');
    }
  }, [activeTask]);

  const dismissTask = useCallback(() => {
    setActiveTask(null);
  }, []);

  const dismissFinishedTask = useCallback(() => {
    setActiveTask((prev) => (prev && prev.status !== 'running' ? null : prev));
  }, []);

  return {
    activeTask,
    isRunning: activeTask?.status === 'running',
    startTask,
    cancelTask,
    dismissTask,
    dismissFinishedTask,
  };
}
