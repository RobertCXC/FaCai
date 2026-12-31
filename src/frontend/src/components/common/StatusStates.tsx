import React from 'react';
import { AlertCircle, Loader2 } from 'lucide-react';

interface ErrorBannerProps {
  message: string;
  onDismiss?: () => void;
  variant?: 'card' | 'inline';
  className?: string;
}

export const ErrorBanner: React.FC<ErrorBannerProps> = ({
  message,
  onDismiss,
  variant = 'card',
  className = '',
}) => {
  const baseClass =
    variant === 'card'
      ? 'rounded-xl bg-crimson-bg px-4 py-3 text-xs text-crimson shadow-card flex items-center justify-between'
      : 'rounded-lg bg-crimson-bg px-3.5 py-2.5 text-xs text-crimson flex items-center justify-between';

  return (
    <div role="alert" className={`${baseClass} ${className}`.trim()}>
      <span>{message}</span>
      {onDismiss && (
        <button
          type="button"
          onClick={onDismiss}
          className="text-crimson hover:underline ml-4 font-medium cursor-pointer shrink-0"
        >
          关闭
        </button>
      )}
    </div>
  );
};

interface LoadingStateProps {
  text?: string;
  className?: string;
}

export const LoadingState: React.FC<LoadingStateProps> = ({
  text = '正在加载...',
  className = 'py-16',
}) => {
  return (
    <div
      className={`${className} flex flex-col items-center justify-center gap-2 text-ink-secondary text-xs`}
    >
      <Loader2 className="w-5 h-5 animate-spin text-brand" />
      <span>{text}</span>
    </div>
  );
};

interface EmptyStateProps {
  icon?: React.ReactNode;
  title: React.ReactNode;
  description?: React.ReactNode;
  action?: React.ReactNode;
  className?: string;
}

export const EmptyState: React.FC<EmptyStateProps> = ({
  icon,
  title,
  description,
  action,
  className = 'rounded-xl bg-surface shadow-card py-20 text-center space-y-2.5 px-4',
}) => {
  return (
    <div className={className}>
      {icon ?? <AlertCircle className="w-7 h-7 text-ink-muted mx-auto" />}
      <div className="text-sm font-semibold text-ink">{title}</div>
      {description && (
        <p className="text-xs text-ink-secondary max-w-md mx-auto leading-relaxed">
          {description}
        </p>
      )}
      {action}
    </div>
  );
};
