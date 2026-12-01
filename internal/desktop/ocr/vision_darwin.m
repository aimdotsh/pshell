// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#include <string.h>

char *pshellRecognizeText(const void *pixels, int width, int height, char **message) {
    @autoreleasepool {
        size_t stride = (size_t)width * 4;
        CGDataProviderRef provider = CGDataProviderCreateWithData(NULL, pixels, stride * height, NULL);
        if (!provider) return NULL;
        CGColorSpaceRef color = CGColorSpaceCreateDeviceRGB();
        CGImageRef image = CGImageCreate(width, height, 8, 32, stride, color,
            kCGBitmapByteOrder32Little | kCGImageAlphaNoneSkipFirst,
            provider, NULL, false, kCGRenderingIntentDefault);
        CGColorSpaceRelease(color);
        CGDataProviderRelease(provider);
        if (!image) return NULL;

        VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
        request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        NSArray *supported = [request supportedRecognitionLanguagesAndReturnError:NULL];
        NSMutableArray *languages = [NSMutableArray array];
        for (NSString *language in @[@"zh-Hans", @"zh-Hant", @"en-US"]) {
            if ([supported containsObject:language]) [languages addObject:language];
        }
        if (languages.count) request.recognitionLanguages = languages;
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
        NSError *error = nil;
        BOOL ok = [handler performRequests:@[request] error:&error];
        NSMutableArray *results = [NSMutableArray array];
        if (ok) {
            for (VNRecognizedTextObservation *observation in request.results) {
                VNRecognizedText *candidate = [observation topCandidates:1].firstObject;
                if (!candidate) continue;
                CGRect r = observation.boundingBox;
                [results addObject:@{
                    @"Text": candidate.string, @"X": @(r.origin.x), @"Y": @(r.origin.y),
                    @"W": @(r.size.width), @"H": @(r.size.height), @"Confidence": @(candidate.confidence)
                }];
            }
        }
        [handler release];
        [request release];
        CGImageRelease(image);
        NSData *data = ok ? [NSJSONSerialization dataWithJSONObject:results options:0 error:&error] : nil;
        if (!data) {
            *message = strdup((error.localizedDescription ?: @"Vision text recognition failed").UTF8String);
            return NULL;
        }
        NSString *json = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
        return json ? strdup(json.UTF8String) : NULL;
    }
}
