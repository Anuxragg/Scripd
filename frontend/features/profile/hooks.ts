"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError } from "@/lib/api/client";
import { useCurrentUser } from "@/features/auth/hooks";
import {
  getProfile,
  getProfileStats,
  updateProfile,
  addFavoriteBook,
  removeFavoriteBook,
  getFollowStatus,
  getFollowers,
  followUser,
  unfollowUser,
  type FollowStatus,
  type PublicProfile,
  type UpdateProfileInput,
  type AddFavoriteBookInput,
} from "@/features/profile/api";

export function useProfile(username: string) {
  return useQuery({
    queryKey: ["users", "profile", username.toLowerCase()],
    queryFn: () => getProfile(username),
    enabled: Boolean(username.trim()),
    staleTime: 60_000,
  });
}

export function useProfileStats(username: string) {
  return useQuery({
    queryKey: ["users", "stats", username.toLowerCase()],
    queryFn: () => getProfileStats(username),
    enabled: Boolean(username.trim()),
    staleTime: 60_000,
  });
}

export function useFollowStatus(username: string) {
  const userQuery = useCurrentUser();
  const viewer = userQuery.data?.username?.toLowerCase() ?? "anonymous";
  return useQuery({
    queryKey: ["users", "follow-status", viewer, username.toLowerCase()],
    queryFn: () => getFollowStatus(username),
    enabled: Boolean(username.trim()),
    staleTime: 5_000,
  });
}

export function useFollowers(username: string, enabled = true) {
  return useQuery({
    queryKey: ["users", "followers", username.toLowerCase()],
    queryFn: () => getFollowers(username),
    enabled: enabled && Boolean(username.trim()),
    staleTime: 15_000,
    refetchInterval: 30_000,
  });
}

export function useFollowUser(username: string) {
  const queryClient = useQueryClient();
  const userQuery = useCurrentUser();
  const viewer = userQuery.data?.username?.toLowerCase() ?? "anonymous";
  const statusKey = ["users", "follow-status", viewer, username.toLowerCase()] as const;

  return useMutation({
    mutationFn: () => followUser(username),
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: statusKey });
      const previous = queryClient.getQueryData<FollowStatus>(statusKey);
      queryClient.setQueryData<FollowStatus>(statusKey, (current) => ({
        is_following: true,
        followers_count: current ? current.followers_count + 1 : 1,
        following_count: current?.following_count ?? 0,
      }));
      return { previous };
    },
    onError: (err, _vars, context) => {
      if (err instanceof ApiError && err.status === 409) {
        return;
      }
      if (context?.previous !== undefined) {
        queryClient.setQueryData(statusKey, context.previous);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({
        queryKey: ["users", "follow-status"],
      });
      queryClient.invalidateQueries({
        queryKey: ["users", "stats", username.toLowerCase()],
      });
      queryClient.invalidateQueries({
        queryKey: ["users", "followers", username.toLowerCase()],
      });
      queryClient.invalidateQueries({
        queryKey: ["feed"],
      });
    },
  });
}

export function useUnfollowUser(username: string) {
  const queryClient = useQueryClient();
  const userQuery = useCurrentUser();
  const viewer = userQuery.data?.username?.toLowerCase() ?? "anonymous";
  const statusKey = ["users", "follow-status", viewer, username.toLowerCase()] as const;

  return useMutation({
    mutationFn: () => unfollowUser(username),
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: statusKey });
      const previous = queryClient.getQueryData<FollowStatus>(statusKey);
      queryClient.setQueryData<FollowStatus>(statusKey, (current) => ({
        is_following: false,
        followers_count: current ? Math.max(0, current.followers_count - 1) : 0,
        following_count: current?.following_count ?? 0,
      }));
      return { previous };
    },
    onError: (err, _vars, context) => {
      if (err instanceof ApiError && err.status === 409) {
        return;
      }
      if (context?.previous !== undefined) {
        queryClient.setQueryData(statusKey, context.previous);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({
        queryKey: ["users", "follow-status"],
      });
      queryClient.invalidateQueries({
        queryKey: ["users", "stats", username.toLowerCase()],
      });
      queryClient.invalidateQueries({
        queryKey: ["users", "followers", username.toLowerCase()],
      });
      queryClient.invalidateQueries({
        queryKey: ["feed"],
      });
    },
  });
}

export function useUpdateProfile(username?: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: UpdateProfileInput) => updateProfile(input),
    onSuccess: (updatedProfile) => {
      queryClient.invalidateQueries({ queryKey: ["users"] });
      queryClient.invalidateQueries({ queryKey: ["auth", "current-user"] });
      if (username) {
        queryClient.invalidateQueries({
          queryKey: ["users", "profile", username.toLowerCase()],
        });
      }
      if (updatedProfile?.username) {
        queryClient.setQueryData(
          ["users", "profile", updatedProfile.username.toLowerCase()],
          updatedProfile,
        );
      }
    },
  });
}

export function useAddFavoriteBook(username: string) {
  const queryClient = useQueryClient();
  const profileKey = ["users", "profile", username.toLowerCase()] as const;
  return useMutation({
    mutationFn: (input: AddFavoriteBookInput) => addFavoriteBook(input),
    onSuccess: async (favorite) => {
      queryClient.setQueryData<PublicProfile>(profileKey, (current) => {
        if (!current) return current;
        const favoriteBooks = current.favorite_books.filter(
          (book) => book.open_library_key !== favorite.open_library_key,
        );
        return {
          ...current,
          favorite_books: [...favoriteBooks, favorite].sort((a, b) => a.position - b.position),
        };
      });
      await queryClient.invalidateQueries({ queryKey: profileKey });
    },
  });
}

export function useRemoveFavoriteBook(username: string) {
  const queryClient = useQueryClient();
  const profileKey = ["users", "profile", username.toLowerCase()] as const;
  return useMutation({
    mutationFn: (openLibraryKey: string) => removeFavoriteBook(openLibraryKey),
    onSuccess: async (_result, openLibraryKey) => {
      queryClient.setQueryData<PublicProfile>(profileKey, (current) => {
        if (!current) return current;
        const remainingFavorites = current.favorite_books.filter(
          (book) => book.open_library_key !== openLibraryKey,
        );
        return { ...current, favorite_books: remainingFavorites };
      });
      await queryClient.invalidateQueries({ queryKey: profileKey });
    },
  });
}
